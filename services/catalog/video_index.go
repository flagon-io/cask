package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Keep large directory scans off the playback database's single connection.
// Only Catalog opens this file. Views never substitute for live availability.
const videoIndexSchema = `
 CREATE TABLE IF NOT EXISTS settings(
  id INTEGER PRIMARY KEY CHECK (id=1), revision INTEGER, cadence TEXT,
  scanned TEXT, failed INTEGER, folders TEXT
 );
 INSERT OR IGNORE INTO settings VALUES(1,0,'watch','',0,'[]');
 CREATE TABLE IF NOT EXISTS files(
  path TEXT PRIMARY KEY, kind TEXT, bytes INTEGER, issue TEXT, signature TEXT, change TEXT, at TEXT
 ) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS stream_settings(
  id INTEGER PRIMARY KEY CHECK (id=1), enabled INTEGER NOT NULL
 );
 INSERT OR IGNORE INTO stream_settings VALUES(1,0);
 CREATE TABLE IF NOT EXISTS video_streams(
  file TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, state TEXT NOT NULL,
  checked TEXT NOT NULL, result TEXT NOT NULL
 ) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS video_totals(
  day TEXT PRIMARY KEY, scanned TEXT NOT NULL, bytes INTEGER NOT NULL
 ) WITHOUT ROWID;
 CREATE TABLE IF NOT EXISTS changes(
  path TEXT, kind TEXT, bytes INTEGER, issue TEXT, change TEXT, at TEXT
 );
 CREATE TRIGGER IF NOT EXISTS record_video_add AFTER INSERT ON files WHEN new.change<>'baseline' BEGIN
  INSERT INTO changes VALUES(new.path,new.kind,new.bytes,new.issue,new.change,new.at);
 END;
 CREATE TRIGGER IF NOT EXISTS record_video_change AFTER UPDATE ON files BEGIN
  INSERT INTO changes VALUES(new.path,new.kind,new.bytes,new.issue,new.change,new.at);
 END;`

func (s *Service) videoIndexPath() string {
	return filepath.Join(filepath.Dir(s.configPath), "video-index.sqlite")
}

func (s *Service) openVideoIndex(ctx context.Context) (*sql.DB, error) {
	if s.library == "" || s.configPath == "" {
		return nil, errPersistence
	}
	path, err := filepath.Abs(s.videoIndexPath())
	if err != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return nil, errPersistence
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil || f.Close() != nil {
		return nil, errPersistence
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(3000)&_txlock=immediate"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, videoIndexSchema); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type videoIndexScan struct {
	watch   *videoWatch
	insert  *sql.Stmt
	folders []string
}

func (v *videoIndexScan) add(ctx context.Context, path, kind, issue string, info os.FileInfo, scope string, first, last int) error {
	if !utf8.ValidString(path) || len(path) > 4096 {
		return errPersistence
	}
	signature := indexSignature(path, info)
	_, err := v.insert.ExecContext(ctx, filepath.ToSlash(path), kind, info.Size(), issue, signature, scope, first, last)
	return err
}

// Stage the whole walk in a temporary table. Failed scans, including a
// disappearing media mount, cannot turn the saved inventory into removals.
func (s *Service) scanVideos(ctx context.Context, db *sql.DB, now time.Time, watch *videoWatch) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var previous, folders string
	if err := tx.QueryRowContext(ctx, "SELECT scanned,folders FROM settings WHERE id=1").Scan(&previous, &folders); err != nil {
		return err
	}
	var expected []string
	if json.Unmarshal([]byte(folders), &expected) != nil {
		return errPersistence
	}
	root, err := os.OpenRoot(s.library)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE observed(path TEXT PRIMARY KEY,kind TEXT,bytes INTEGER,issue TEXT,signature TEXT,scope TEXT,first_ep INTEGER,last_ep INTEGER) WITHOUT ROWID"); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "INSERT INTO observed VALUES(?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	scan := videoIndexScan{insert: stmt, watch: watch}
	_, err = readLibrary(ctx, root, nil, &scan)
	stmt.Close()
	if err != nil {
		return err
	}
	// An empty first installation still needs a watch on the root.
	if len(scan.folders) == 0 && previous == "" && len(expected) == 0 && watch != nil {
		_, err = tx.ExecContext(ctx, "DROP TABLE observed; UPDATE settings SET failed=0 WHERE id=1")
		if err != nil {
			return err
		}
		return tx.Commit()
	}
	if len(scan.folders) == 0 || slices.ContainsFunc(expected, func(f string) bool { return !slices.Contains(scan.folders, f) }) {
		return errors.New("missing media directory")
	}
	for _, dir := range scan.folders {
		info, e := root.Lstat(dir)
		if e != nil || !info.IsDir() {
			return errors.New("media directory changed")
		}
	}
	// Mark every file in an overlap, including the interior of a combined
	// episode. Keep unrelated shows and different seasons independent.
	if _, err := tx.ExecContext(ctx, `UPDATE observed SET issue='overlap' WHERE path IN (
 SELECT path FROM (
   SELECT path,first_ep,last_ep,
    max(last_ep) OVER (PARTITION BY scope ORDER BY first_ep,path ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING) AS previous_end,
    lead(first_ep) OVER (PARTITION BY scope ORDER BY first_ep,path) AS next_start
   FROM observed WHERE scope<>''
 ) WHERE first_ep<=previous_end OR last_ep>=next_start)`); err != nil {
		return err
	}
	data, _ := json.Marshal(scan.folders)
	at := now.UTC().Format(time.RFC3339Nano)
	// A baseline should never bury actual changes under thousands of additions.
	first := "added"
	if previous == "" {
		first = "baseline"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO files(path,kind,bytes,issue,signature,change,at)
 SELECT path,kind,bytes,issue,signature,?,? FROM observed WHERE true
 ON CONFLICT(path) DO UPDATE SET
 kind=excluded.kind,bytes=excluded.bytes,issue=excluded.issue,signature=excluded.signature,
 change=CASE WHEN files.change='missing' THEN 'returned' ELSE 'changed' END,at=excluded.at
 WHERE files.change='missing' OR files.signature<>excluded.signature OR files.issue<>excluded.issue`, first, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE files SET change='missing',at=?
 WHERE change<>'missing' AND NOT EXISTS(SELECT 1 FROM observed WHERE observed.path=files.path)`, at); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM video_streams WHERE state='rescan' OR NOT EXISTS(SELECT 1 FROM observed WHERE observed.path=video_streams.file AND observed.signature=video_streams.fingerprint);
 DROP TABLE observed;
 DELETE FROM changes WHERE rowid < (SELECT rowid FROM changes ORDER BY rowid DESC LIMIT 1 OFFSET 9999);
 DELETE FROM files WHERE path IN (SELECT path FROM files WHERE change='missing' ORDER BY at DESC,path LIMIT -1 OFFSET 250000)`); err != nil {
		return err
	}
	if err := recordVideoTotal(ctx, tx, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE settings SET scanned=?,failed=0,folders=? WHERE id=1", at, string(data)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) runVideoCheck(ctx context.Context, db *sql.DB, now time.Time, watch *videoWatch) error {
	s.videoScanning.Store(true)
	defer s.videoScanning.Store(false)
	if err := s.scanVideos(ctx, db, now, watch); err != nil {
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if _, saveErr := db.ExecContext(save, "UPDATE settings SET failed=1 WHERE id=1"); saveErr != nil {
			return saveErr
		}
		return err
	}
	s.invalidateInventory()
	return nil
}

func (s *Service) checkVideoSchedule(ctx context.Context, watch *videoWatch, open func() directoryWatch) error {
	s.videoIndexMu.Lock()
	defer s.videoIndexMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	db, err := s.openVideoIndex(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	defer s.publishVideoScan(ctx, db)
	var interval, at string
	if err := db.QueryRowContext(ctx, "SELECT cadence,scanned FROM settings WHERE id=1").Scan(&interval, &at); err != nil {
		return err
	}
	if interval == "watch" {
		s.videoWatchStatus = "fallback"
		watch.dirs = open()
		if err := s.runVideoCheck(ctx, db, time.Now().UTC(), watch); err != nil {
			watch.stop()
			return err
		}
		if watch.dirs != nil {
			s.videoWatchStatus = "active"
		}
		return nil
	}
	duration := map[string]time.Duration{"hourly": time.Hour, "daily": 24 * time.Hour}[interval]
	last, _ := time.Parse(time.RFC3339Nano, at)
	if duration == 0 || time.Since(last) < duration {
		return nil
	}
	return s.runVideoCheck(ctx, db, time.Now().UTC(), nil)
}

func videoIndexPage(ctx context.Context, db *sql.DB, view, search string, offset int) (contract.VideoIndexPage, error) {
	page := contract.VideoIndexPage{Entries: []contract.VideoIndexEntry{}}
	if err := db.QueryRowContext(ctx, "SELECT revision,cadence,scanned,failed,(SELECT enabled FROM stream_settings WHERE id=1) FROM settings WHERE id=1").Scan(&page.Settings.Revision, &page.Settings.Interval, &page.LastScan, &page.Failed, &page.Settings.Streams); err != nil {
		return page, err
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE change<>'missing'),count(*) FILTER (WHERE change='missing'),count(*) FILTER (WHERE issue<>'' AND change<>'missing'),
 count(*) FILTER (WHERE change<>'missing' AND state IS NULL),
 count(*) FILTER (WHERE change<>'missing' AND state<>'ok')`+indexedStreams).Scan(&page.Present, &page.Missing, &page.Issues, &page.Unchecked, &page.StreamWarnings); err != nil {
		return page, err
	}
	if page.LastScan != "" {
		var err error
		page.Growth, err = videoGrowth(ctx, db, page.LastScan)
		if err != nil {
			return page, err
		}
	}
	query, order := indexedStreams+" WHERE change<>'missing'", " ORDER BY path"
	streams := "coalesce(result,'')"
	switch view {
	case "missing":
		query = " FROM files WHERE change='missing'"
		streams = "''"
	case "streams":
		query += " AND state<>'ok'"
	case "unchecked":
		query += " AND state IS NULL"
	case "issues":
		query += " AND issue<>''"
	case "changes":
		query = " FROM changes WHERE 1"
		streams = "''"
		order = " ORDER BY rowid DESC"
	}
	query += " AND instr(lower(path),lower(?))>0"
	search = strings.TrimSpace(search)
	if err := db.QueryRowContext(ctx, "SELECT count(*)"+query, search).Scan(&page.Total); err != nil {
		return page, err
	}
	rows, err := db.QueryContext(ctx, "SELECT path,kind,bytes,issue,change,at,"+streams+query+order+" LIMIT 50 OFFSET ?", search, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var e contract.VideoIndexEntry
		var data string
		if err := rows.Scan(&e.File, &e.Kind, &e.Bytes, &e.Issue, &e.Change, &e.At, &data); err != nil {
			return page, err
		}
		if data != "" && json.Unmarshal([]byte(data), &e.Streams) != nil {
			return page, errPersistence
		}
		page.Entries = append(page.Entries, e)
	}
	return page, rows.Err()
}
