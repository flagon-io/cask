package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Only the transition from pending to review can authorize a quota POST.
// On interruption a reservation stays in review. The successful receipt
// marks the job imported in the transaction that publishes the track.
const subtitleJobSchema = `
 CREATE TABLE IF NOT EXISTS subtitle_jobs (
 id TEXT PRIMARY KEY, video TEXT NOT NULL, language TEXT NOT NULL, kind TEXT NOT NULL,
 scope TEXT NOT NULL, title TEXT NOT NULL, status TEXT NOT NULL, message TEXT NOT NULL,
 checks INTEGER NOT NULL DEFAULT 0, due INTEGER NOT NULL, expires INTEGER NOT NULL,
 selection TEXT NOT NULL DEFAULT ''
 );
 CREATE UNIQUE INDEX IF NOT EXISTS pending_subtitle_rule ON subtitle_jobs(video,language,kind) WHERE status='pending';`

const subtitleJobQuery = "SELECT id,video,language,kind,scope,title,status,message,checks,due,expires FROM subtitle_jobs"

func subtitleScope(v *localVideo, lang, kind string) string {
	return subtitleSelection(v, lang, kind, contract.SubtitleCandidate{})
}

func readSubtitleJob(row interface{ Scan(...any) error }) (contract.SubtitleJob, error) {
	var j contract.SubtitleJob
	var due, expires int64
	err := row.Scan(&j.ID, &j.Video, &j.Language, &j.Kind, &j.ScheduleKey, &j.Title, &j.Status, &j.Message, &j.Checks, &due, &expires)
	if err == nil {
		j.Expires = time.Unix(expires, 0).UTC().Format(time.RFC3339)
		if j.Status == "pending" {
			j.Next = time.Unix(due, 0).UTC().Format(time.RFC3339)
		}
	}
	return j, err
}

func subtitleJobs(ctx context.Context, db *sql.DB) (contract.SubtitleJobs, error) {
	out := contract.SubtitleJobs{Enabled: downloadsEnabled(), Items: []contract.SubtitleJob{}}
	rows, err := db.QueryContext(ctx, subtitleJobQuery+" ORDER BY status='pending' DESC, rowid DESC LIMIT 256")
	if err != nil {
		return out, errPersistence
	}
	defer rows.Close()
	for rows.Next() {
		j, err := readSubtitleJob(rows)
		if err != nil {
			return out, errPersistence
		}
		out.Items = append(out.Items, j)
	}
	if rows.Err() != nil {
		return out, errPersistence
	}
	return out, nil
}

var errPlan = errors.New("Check the current subtitle match, existing schedules and available slots before scheduling")

func validSubtitleRule(language, kind string) bool {
	return slices.Contains(strings.Split("en,es,fr,de,pt,pt-br,it,nl,sv,da,no,fi,pl,uk,ru,tr,ar,he,hi,ja,ko,zh,zh-hans,zh-hant", ","), language) &&
		slices.Contains([]string{"full", "forced", "accessible"}, kind)
}

func (s *Service) scheduleSubtitle(ctx context.Context, db *sql.DB, d snapshot, id string, in contract.SubtitlePlan, now time.Time) (contract.SubtitleJob, error) {
	var none contract.SubtitleJob
	v := d.files[in.Video]
	if !ident.ValidV7(id) || !downloadsEnabled() || v == nil || !searchable(v) ||
		!validSubtitleRule(in.Language, in.Kind) || in.ScheduleKey != subtitleScope(v, in.Language, in.Kind) {
		return none, errPlan
	}
	f, err := v.open(s.library)
	if err != nil {
		return none, errPlan
	}
	f.Close()
	title := ""
	for _, item := range d.items {
		if item.ID == localID+":"+v.titleID {
			title = item.Title
			break
		}
	}
	if title == "" {
		return none, errPlan
	}
	if v.track.Episode > 0 {
		title += fmt.Sprintf(" · S%02dE%02d", v.track.Season, v.track.Episode)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return none, errPersistence
	}
	defer tx.Rollback()
	get := func() (contract.SubtitleJob, error) {
		return readSubtitleJob(tx.QueryRowContext(ctx, subtitleJobQuery+" WHERE id=?", id))
	}
	if j, err := get(); err == nil {
		if j.SubtitlePlan != in {
			return none, errPlan
		}
		return j, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return none, errPersistence
	}
	// A stale PUT must not recreate an authorization after history eviction.
	stamp, err := strconv.ParseInt(strings.ReplaceAll(id[:13], "-", ""), 16, 64)
	if err != nil || now.Sub(time.UnixMilli(stamp)).Abs() > 24*time.Hour {
		return none, errPlan
	}
	var active int
	if tx.QueryRowContext(ctx, "SELECT count(*) FROM subtitle_jobs WHERE status='pending'").Scan(&active) != nil {
		return none, errPersistence
	}
	if active >= 100 {
		return none, errPlan
	}
	// Never evict a live authorization. Keep completed IDs through their
	// full consent period so replay cannot schedule another download.
	if _, err = tx.ExecContext(ctx, `DELETE FROM subtitle_jobs WHERE rowid IN (
 SELECT rowid FROM subtitle_jobs WHERE status!='pending' AND expires<=?
 ORDER BY rowid LIMIT max(0,(SELECT count(*) FROM subtitle_jobs)-255))`, now.Unix()); err != nil {
		return none, errPersistence
	}
	result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO subtitle_jobs(id,video,language,kind,scope,title,status,message,due,expires)
 SELECT ?,?,?,?,?,?,'pending','Waiting for the first check.',?,? WHERE (SELECT count(*) FROM subtitle_jobs)<256`, id, in.Video, in.Language, in.Kind, in.ScheduleKey, title, now.Unix(), now.Add(7*24*time.Hour).Unix())
	if err != nil {
		return none, errPersistence
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return none, errPlan
	}
	job, err := get()
	if err != nil || tx.Commit() != nil {
		return none, errPersistence
	}
	return job, nil
}

func (s *Service) registerSubtitleJobs(register func(string, func(http.ResponseWriter, *http.Request, snapshot, string))) {
	handle := func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
		if r.Header.Get("X-Cask-Admin") != "true" {
			http.Error(w, "Forbidden", 403)
			return
		}
		ctx := r.Context()
		db, err := s.progressStore()
		if err != nil {
			connectionResponse(w, nil, errPersistence)
			return
		}
		if r.Method == "GET" {
			out, err := subtitleJobs(ctx, db)
			connectionResponse(w, out, err)
			return
		}
		id := r.PathValue("id")
		if !ident.ValidV7(id) {
			http.Error(w, "Invalid job ID", 422)
			return
		}
		if r.Method == "DELETE" {
			_, err := db.ExecContext(ctx, "UPDATE subtitle_jobs SET status='cancelled',message='Future checks cancelled.' WHERE id=? AND status='pending'", id)
			if err != nil {
				connectionResponse(w, nil, errPersistence)
				return
			}
			job, err := readSubtitleJob(db.QueryRowContext(ctx, subtitleJobQuery+" WHERE id=?", id))
			if errors.Is(err, sql.ErrNoRows) {
				err = errNotFound
			} else if err != nil {
				err = errPersistence
			}
			connectionResponse(w, job, err)
			return
		}
		if !downloadsEnabled() {
			http.Error(w, "Forbidden", 403)
			return
		}
		var in contract.SubtitlePlan
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid subtitle plan", 422)
			return
		}
		job, err := s.scheduleSubtitle(ctx, db, d, id, in, time.Now())
		if err == errPlan {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
			return
		}
		connectionResponse(w, job, err)
	}
	register("GET /v1/playback/subtitle-jobs", handle)
	register("PUT /v1/playback/subtitle-jobs/{id}", handle)
	register("DELETE /v1/playback/subtitle-jobs/{id}", handle)
}
