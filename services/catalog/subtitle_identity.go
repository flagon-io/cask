package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Keep evidence separate from the v1 cue and receipt tables. A legacy track
// has no provider provenance and can never be automatically upgraded.
const subtitleIdentitySchema = `
CREATE TABLE IF NOT EXISTS subtitle_identity (
 video TEXT PRIMARY KEY, anchor TEXT NOT NULL, sample TEXT NOT NULL
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS subtitle_auto_files (
 anchor TEXT NOT NULL, provider_file INTEGER NOT NULL, PRIMARY KEY(anchor,provider_file)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS subtitle_origin (
 video TEXT NOT NULL, track TEXT NOT NULL, provider_file INTEGER NOT NULL, score INTEGER NOT NULL, PRIMARY KEY(video,track)
) WITHOUT ROWID;
CREATE TRIGGER IF NOT EXISTS forget_subtitle_origin AFTER DELETE ON imported_subtitles
BEGIN
 DELETE FROM subtitle_origin WHERE video=OLD.video AND track=OLD.id;
 DELETE FROM subtitle_identity WHERE video=OLD.video AND NOT EXISTS(SELECT 1 FROM imported_subtitles WHERE video=OLD.video);
END;`

type subtitleOrigin struct {
	video     *localVideo
	candidate contract.SubtitleCandidate
	message   string
}

// movieKey includes the Linux device, inode, size and modification time.
// Substitute the canonical media identity for the path so a rename is stable.
func subtitleAnchor(v *localVideo) string {
	if v == nil || v.info == nil || !searchable(v) {
		return ""
	}
	t := v.track
	return movieKey(fmt.Sprintf("%s/%d/%d/%d/%s", v.providerID, t.Season, t.Episode, t.EpisodeEnd, t.Edition), v.info)
}

func (s *Service) subtitleSample(v *localVideo) string {
	f, err := v.open(s.library)
	if err != nil {
		return ""
	}
	defer f.Close()
	size := v.info.Size()
	if size <= 0 {
		return ""
	}
	h := sha256.New()
	n := min(size, int64(32768))
	for _, offset := range []int64{0, (size - n) / 2, size - n} {
		if _, err := io.CopyN(h, io.NewSectionReader(f, offset, n), n); err != nil {
			return ""
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// Reconcile only a unique old and new identity in a complete local scan.
// Never match by a release name alone or merge two sets of captions.
func (s *Service) matchRenamedSubtitles(ctx context.Context, d snapshot) error {
	if s.configPath == "" || len(d.files) == 0 {
		return nil
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(s.configPath), "playback.sqlite")); os.IsNotExist(err) {
		return nil
	}
	connected := false
	for _, src := range d.sources {
		if src.ID == localID && src.Status == "connected" {
			connected = true
		}
	}
	if !connected {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	db, err := s.progressStore()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT i.video,coalesce(a.anchor,''),coalesce(a.sample,'')
 FROM imported_subtitles i LEFT JOIN subtitle_identity a ON a.video=i.video`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type identity struct{ video, anchor, sample string }
	var missing []identity
	var legacy []*localVideo
	counts := map[string]int{}
	for rows.Next() {
		var id identity
		if err := rows.Scan(&id.video, &id.anchor, &id.sample); err != nil {
			return err
		}
		counts[id.anchor]++
		if v := d.files[id.video]; v != nil {
			if id.anchor == "" && len(legacy) < 32 && subtitleAnchor(v) != "" {
				legacy = append(legacy, v)
			}
		} else if id.anchor != "" {
			missing = append(missing, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range legacy {
		if sample := s.subtitleSample(v); sample != "" {
			if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO subtitle_identity(video,anchor,sample) SELECT ?,?,? WHERE EXISTS(SELECT 1 FROM imported_subtitles WHERE video=?)`, v.track.ID, subtitleAnchor(v), sample, v.track.ID); err != nil {
				return err
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	candidates := map[string]*localVideo{}
	for _, v := range d.files {
		key := subtitleAnchor(v)
		if key == "" || counts[key] != 1 {
			continue
		}
		if _, duplicate := candidates[key]; duplicate {
			candidates[key] = nil
		} else {
			candidates[key] = v
		}
	}
	for _, old := range missing {
		v := candidates[old.anchor]
		if v == nil || old.sample == "" || s.subtitleSample(v) != old.sample {
			continue
		}
		if err := rebindSubtitles(ctx, db, old.video, v.track.ID, old.anchor, old.sample); err != nil {
			return err
		}
	}
	return nil
}

func rebindSubtitles(ctx context.Context, db *sql.DB, old, video, anchor, sample string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE subtitle_identity SET video=? WHERE video=? AND anchor=? AND sample=?
 AND NOT EXISTS(SELECT 1 FROM imported_subtitles WHERE video=?)`, video, old, anchor, sample, video)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil
	}
	// Keep the original cue IDs stable for player preferences. Previously issued
	// download selections are file-specific and cannot authorize another POST.
	for _, table := range []string{"imported_subtitles", "subtitle_downloads", "subtitle_origin"} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET video=? WHERE video=?", video, old); err != nil {
			return err
		}
	}
	return tx.Commit()
}
