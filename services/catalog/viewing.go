package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const viewingSchema = `
CREATE INDEX IF NOT EXISTS playback_by_video ON playback_progress(video);
CREATE INDEX IF NOT EXISTS playback_by_date ON playback_progress(updated_at);
CREATE TABLE IF NOT EXISTS viewing_daily(
 day TEXT PRIMARY KEY, starts INTEGER NOT NULL, finishes INTEGER NOT NULL, seconds REAL NOT NULL
) WITHOUT ROWID;
`

// Store only daily totals alongside the successful progress mutation. No
// additional viewer history, writes for private sessions, or replayed counts.
func recordViewing(tx *sql.Tx, old, next contract.PlaybackProgress) error {
	now, err := time.Parse(time.RFC3339Nano, next.UpdatedAt)
	if err != nil {
		return err
	}
	last, _ := time.Parse(time.RFC3339Nano, old.UpdatedAt)
	gap := now.Sub(last)
	started := old.Revision == 0 || gap >= 30*time.Minute || old.Completed && !next.Completed
	finished := next.Completed && !old.Completed
	seconds := next.Seconds - old.Seconds
	if started || gap <= 0 || gap > 30*time.Second || seconds <= 0 || seconds > gap.Seconds()+2 {
		seconds = 0
	} else {
		seconds = min(seconds, gap.Seconds())
	}
	_, err = tx.Exec(`INSERT INTO viewing_daily(day,starts,finishes,seconds) VALUES(?,?,?,?)
 ON CONFLICT(day) DO UPDATE SET starts=starts+excluded.starts,finishes=finishes+excluded.finishes,seconds=seconds+excluded.seconds`,
		now.Format(time.DateOnly), started, finished, seconds)
	if err == nil {
		_, err = tx.Exec("DELETE FROM viewing_daily WHERE day<?", now.AddDate(0, 0, -29).Format(time.DateOnly))
	}
	return err
}

func (s *Service) viewingReport(ctx context.Context, now time.Time) (contract.ViewingReport, error) {
	now = now.UTC()
	out := contract.ViewingReport{AsOf: now.Format(time.RFC3339Nano)}
	db, err := s.progressStore()
	if err != nil {
		return out, err
	}
	for i := 29; i >= 0; i-- {
		out.Days = append(out.Days, contract.ViewingDay{Date: now.AddDate(0, 0, -i).Format(time.DateOnly)})
	}
	first := out.Days[0].Date
	// One consistent snapshot even as a browser updates a position.
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, errPersistence
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT viewer),count(DISTINCT video),
 count(DISTINCT CASE WHEN julianday(updated_at)>=julianday(?) THEN viewer END)
 FROM playback_progress WHERE updated_at>=? AND julianday(updated_at)<=julianday(?) AND seconds>0`,
		now.Add(-2*time.Minute).Format(time.RFC3339Nano), first, out.AsOf).Scan(&out.Viewers, &out.Videos, &out.RecentViewers)
	if err != nil {
		return out, errPersistence
	}
	rows, err := tx.QueryContext(ctx, "SELECT day,starts,finishes,cast(seconds as integer) FROM viewing_daily WHERE day>=?", first)
	if err != nil {
		return out, errPersistence
	}
	defer rows.Close()
	for rows.Next() {
		var day contract.ViewingDay
		if rows.Scan(&day.Date, &day.Starts, &day.Finishes, &day.Seconds) != nil {
			return out, errPersistence
		}
		for i, d := range out.Days {
			if d.Date == day.Date {
				out.Days[i] = day
				break
			}
		}
	}
	if rows.Err() != nil {
		return out, errPersistence
	}
	return out, nil
}

// Never infer a completion from a missing position or the passage of time.
// The requester must finish this generation after import. A paused rewatch,
// unfinished household view or recent save protects it.
func (s *Service) viewingChecks(ctx context.Context, files map[string]*localVideo, checks []contract.ViewingCheck, now time.Time) ([]contract.ViewingDecision, error) {
	db, err := s.progressStore()
	if err != nil {
		return nil, err
	}
	out := make([]contract.ViewingDecision, len(checks))
	for i, q := range checks {
		out[i].Video = q.Video
		since, err := time.Parse(time.RFC3339Nano, q.Since)
		if err != nil || files[q.Video] == nil || q.Requester == "" || len(q.Requester) > 256 || q.Days < 1 || q.Days > 3650 {
			continue
		}
		viewer := sha256.Sum256([]byte(q.Requester))
		rows, err := db.QueryContext(ctx, "SELECT viewer,completed,seconds,duration,updated_at FROM playback_progress WHERE video=?", q.Video)
		if err != nil {
			return nil, errPersistence
		}
		completed, protected := false, false
		for rows.Next() {
			var key []byte
			var done bool
			var seconds, duration float64
			var at string
			if rows.Scan(&key, &done, &seconds, &duration, &at) != nil {
				rows.Close()
				return nil, errPersistence
			}
			updated, err := time.Parse(time.RFC3339Nano, at)
			if err != nil || !done || seconds != duration || duration <= 0 || updated.Before(since) || updated.After(now.AddDate(0, 0, -q.Days)) {
				protected = true
				break
			}
			if bytes.Equal(viewer[:], key) {
				completed = true
			}
		}
		if rows.Close() != nil || rows.Err() != nil {
			return nil, errPersistence
		}
		out[i].Eligible = completed && !protected
	}
	return out, nil
}

func (s *Service) registerViewing(mux *http.ServeMux, token string) {
	mux.Handle("GET /v1/playback/analytics", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Subject") == "" {
			w.WriteHeader(403)
			return
		}
		result, err := s.viewingReport(r.Context(), time.Now())
		connectionResponse(w, result, err)
	})))
	mux.Handle("POST /v1/availability/viewing", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var checks []contract.ViewingCheck
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&checks) != nil || dec.Decode(new(any)) != io.EOF || len(checks) < 1 || len(checks) > 128 {
			w.WriteHeader(400)
			return
		}
		inventory, err := s.inventory(r.Context())
		if err != nil {
			w.WriteHeader(503)
			return
		}
		result, err := s.viewingChecks(r.Context(), inventory.files, checks, time.Now().UTC())
		connectionResponse(w, result, err)
	})))
}
