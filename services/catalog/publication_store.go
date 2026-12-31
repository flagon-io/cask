package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const publicationSchema = `CREATE TABLE IF NOT EXISTS publication_settings (
 kind TEXT PRIMARY KEY, revision INTEGER NOT NULL, watches BLOB NOT NULL, failed INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;`

func readWatches(ctx context.Context, db *sql.DB, kind string) (contract.PublicationSettings, bool, error) {
	var settings contract.PublicationSettings
	var failed bool
	var data []byte
	err := db.QueryRowContext(ctx, "SELECT revision,watches,failed FROM publication_settings WHERE kind=?", kind).Scan(&settings.Revision, &data, &failed)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, false, nil
	}
	if err != nil || json.Unmarshal(data, &settings.Watches) != nil || !validWatches(kind, settings) {
		return settings, false, errPersistence
	}
	return settings, failed, nil
}

func (s *Service) serveWatches(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	kind := r.URL.Query().Get("kind")
	var in contract.PublicationSettings
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !validWatches(kind, in) {
		w.WriteHeader(422)
		return
	}
	db, err := s.progressStore()
	if err != nil || s.library == "" {
		w.WriteHeader(503)
		return
	}
	data, _ := json.Marshal(in.Watches)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var res sql.Result
	if in.Revision == 0 {
		res, err = db.ExecContext(ctx, "INSERT OR IGNORE INTO publication_settings(kind,revision,watches) VALUES(?,1,?)", kind, data)
	} else {
		res, err = db.ExecContext(ctx, "UPDATE publication_settings SET watches=?,revision=revision+1,failed=CASE WHEN ? THEN 0 ELSE failed END WHERE kind=? AND revision=?", data, len(in.Watches) == 0, kind, in.Revision)
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if count, err := res.RowsAffected(); err != nil || count != 1 {
		w.WriteHeader(412)
		return
	}
	in.Revision++
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(in)
}

func (s *Service) RunPublicationChecks(ctx context.Context) {
	if s.library == "" || s.configPath == "" {
		return
	}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if _, err := os.Stat(s.videoIndexPath()); !errors.Is(err, os.ErrNotExist) {
			if err := s.scheduledVideoCheck(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("Could not refresh the video file index")
			}
		}
		// A deployment that never used the catalog store has no watches.
		// Do not create playback.sqlite just to check for them.
		if _, err := os.Stat(filepath.Join(filepath.Dir(s.configPath), "playback.sqlite")); !errors.Is(err, os.ErrNotExist) {
			for _, kind := range watchedShelves {
				if err := s.checkPublications(ctx, kind); err != nil && ctx.Err() == nil {
					slog.Warn("Could not refresh publication inventory", "collection", kind)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) checkPublications(ctx context.Context, kind string) error {
	db, err := s.progressStore()
	if err != nil {
		return err
	}
	settings, _, err := readWatches(ctx, db, kind)
	if err != nil || len(settings.Watches) == 0 {
		return err
	}
	run, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err = s.collection(run, kind, true)
	if err != nil && ctx.Err() == nil {
		if _, saveErr := db.ExecContext(ctx, "UPDATE publication_settings SET failed=1 WHERE kind=? AND revision=?", kind, settings.Revision); saveErr != nil {
			return saveErr
		}
	}
	return err
}
