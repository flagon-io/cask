package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) serveVideoIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	q := r.URL.Query()
	view := q.Get("view")
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Get("offset") == "" {
		offset, err = 0, nil
	}
	if err != nil || offset < 0 || offset > 500000 || len(q.Get("q")) > 400 || view != "" && view != "all" && view != "missing" && view != "issues" && view != "changes" {
		w.WriteHeader(422)
		return
	}
	if !s.videoIndexMu.TryLock() {
		w.WriteHeader(409)
		return
	}
	defer s.videoIndexMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	db, err := s.openVideoIndex(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer db.Close()
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case "PUT":
		var in contract.VideoIndexSettings
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Revision < 0 || in.Interval != "manual" && in.Interval != "hourly" && in.Interval != "daily" && in.Interval != "watch" {
			w.WriteHeader(422)
			return
		}
		res, err := db.ExecContext(ctx, "UPDATE settings SET revision=revision+1,cadence=? WHERE id=1 AND revision=?", in.Interval, in.Revision)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			w.WriteHeader(412)
			return
		}
		in.Revision++
		if in.Interval == "watch" || s.videoWatchStatus != "" {
			s.videoWatchStatus = ""
			select {
			case s.videoReschedule <- struct{}{}:
			default:
			}
		}
		json.NewEncoder(w).Encode(in)
		return
	case "POST":
		if err := s.runVideoCheck(ctx, db, time.Now().UTC(), nil); err != nil {
			w.WriteHeader(503)
			return
		}
	}
	page, err := videoIndexPage(ctx, db, view, q.Get("q"), offset)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if page.Settings.Interval == "watch" {
		page.WatchStatus = s.videoWatchStatus
		if page.WatchStatus == "" {
			page.WatchStatus = "starting"
		}
	}
	json.NewEncoder(w).Encode(page)
}
