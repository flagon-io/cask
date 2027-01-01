package catalog

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
	_ "modernc.org/sqlite"
)

var staleProgress = errors.New("Playback changed on another device. Reopen the title to resume.")

// Open lazily for catalog state, including private library rules. Keep the
// single writer in Catalog, including in split mode.
func (s *Service) progressStore() (*sql.DB, error) {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	if s.progressDB != nil {
		return s.progressDB, nil
	}
	if s.configPath == "" {
		return nil, errPersistence
	}
	dir, err := filepath.Abs(filepath.Dir(s.configPath))
	if err != nil || os.MkdirAll(dir, 0700) != nil {
		return nil, errPersistence
	}
	path := filepath.Join(dir, "playback.sqlite")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil || f.Close() != nil {
		return nil, errPersistence
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=busy_timeout(3000)&_txlock=immediate"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, errPersistence
	}
	db.SetMaxOpenConns(1)
	var version int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err == nil && version == 0 {
		_, err = db.Exec(`BEGIN IMMEDIATE;
 CREATE TABLE IF NOT EXISTS playback_progress (
 viewer BLOB NOT NULL, video TEXT NOT NULL,
 seconds REAL NOT NULL, duration REAL NOT NULL, completed INTEGER NOT NULL,
 revision INTEGER NOT NULL, updated_at TEXT NOT NULL,
 PRIMARY KEY (viewer,video)
 ) WITHOUT ROWID;
 PRAGMA user_version=1;
 COMMIT;`)
	}
	// Additive table. Existing progress and the v1 progress schema are unchanged.
	if err == nil && version <= 1 {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS imported_subtitles (
   video TEXT NOT NULL, id TEXT NOT NULL, language TEXT NOT NULL, variant TEXT NOT NULL, vtt TEXT NOT NULL,
   PRIMARY KEY(video,id), UNIQUE(video,language,variant)
  ) WITHOUT ROWID`)
	}
	if err == nil && version <= 1 {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS subtitle_downloads (
 video TEXT NOT NULL, selection TEXT NOT NULL, track TEXT NOT NULL,
 PRIMARY KEY(video,selection)
 ) WITHOUT ROWID;
 CREATE TRIGGER IF NOT EXISTS forget_subtitle_download AFTER DELETE ON imported_subtitles
 BEGIN DELETE FROM subtitle_downloads WHERE video=OLD.video AND track=OLD.id; END;`)
	}
	if err == nil && version <= 1 {
		_, err = db.Exec(subtitleJobSchema + subtitleAutomationSchema + subtitleIdentitySchema)
	}
	if err == nil && version <= 1 {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS player_preferences (
 viewer BLOB PRIMARY KEY, preferred TEXT NOT NULL, fallback TEXT NOT NULL
 ) WITHOUT ROWID;` + transferSchema + viewingSchema + collectionSchema + ";" + publicationSchema + ";" + libraryRulesSchema)
	}
	if err != nil || version > 1 {
		db.Close()
		return nil, errPersistence
	}
	s.progressDB = db
	return db, nil
}

func (s *Service) loadProgress(subject string, tracks []contract.PlaybackTrack) error {
	db, err := s.progressStore()
	if err != nil {
		return err
	}
	index := make(map[string]int, len(tracks))
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		index[t.ID] = i
		ids[i] = t.ID
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return errPersistence
	}
	viewer := sha256.Sum256([]byte(subject))
	rows, err := db.Query(`SELECT video,seconds,duration,completed,revision,updated_at
 FROM playback_progress WHERE viewer=? AND video IN (SELECT value FROM json_each(?))`, viewer[:], string(encoded))
	if err != nil {
		return errPersistence
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var p contract.PlaybackProgress
		if rows.Scan(&id, &p.Seconds, &p.Duration, &p.Completed, &p.Revision, &p.UpdatedAt) != nil {
			return errPersistence
		}
		tracks[index[id]].Progress = &p
	}
	if rows.Err() != nil {
		return errPersistence
	}
	return nil
}

func (s *Service) savePosition(subject, id string, in contract.PlaybackWrite) (contract.PlaybackProgress, error) {
	return s.writePosition(subject, id, in, false)
}
func (s *Service) writePosition(subject, id string, in contract.PlaybackWrite, transfer bool) (contract.PlaybackProgress, error) {
	var p contract.PlaybackProgress
	if !(in.Duration > 0 && in.Duration <= 604800 && in.Seconds >= 0 && in.Seconds <= in.Duration) || in.Revision < 0 {
		return p, errors.New("Invalid playback position")
	}
	db, err := s.progressStore()
	if err != nil {
		return p, err
	}
	tx, err := db.Begin()
	if err != nil {
		return p, errPersistence
	}
	defer tx.Rollback()
	viewer := sha256.Sum256([]byte(subject))
	if transfer {
		id, err = progressKey(tx, id, viewer[:])
		if err != nil {
			return p, err
		}
	}
	var old contract.PlaybackProgress
	err = tx.QueryRow(`SELECT seconds,duration,completed,revision,updated_at FROM playback_progress
 WHERE viewer=? AND video=?`, viewer[:], id).Scan(&old.Seconds, &old.Duration, &old.Completed, &old.Revision, &old.UpdatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, errPersistence
	}
	if old.PlaybackPosition == in.PlaybackPosition {
		return old, nil
	}
	if in.Revision != old.Revision {
		return p, staleProgress
	}
	p = contract.PlaybackProgress{PlaybackPosition: in.PlaybackPosition, Revision: old.Revision + 1, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	_, err = tx.Exec(`INSERT INTO playback_progress (viewer,video,seconds,duration,completed,revision,updated_at)
 VALUES (?,?,?,?,?,?,?) ON CONFLICT(viewer,video) DO UPDATE SET
 seconds=excluded.seconds,duration=excluded.duration,completed=excluded.completed,
 revision=excluded.revision,updated_at=excluded.updated_at`, viewer[:], id, p.Seconds, p.Duration, p.Completed, p.Revision, p.UpdatedAt)
	if err != nil || recordViewing(tx, old, p) != nil || tx.Commit() != nil {
		return contract.PlaybackProgress{}, errPersistence
	}
	return p, nil
}
