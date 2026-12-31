package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Acquisition requests a fresh, concrete gap. An old browser revision,
// failed scan or unverified local identity must never authorize a download.
func (s *Service) serveShelfTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" {
		w.WriteHeader(403)
		return
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	index, e1 := strconv.Atoi(q.Get("watch"))
	rev, e2 := strconv.ParseInt(q.Get("revision"), 10, 64)
	issue, e3 := strconv.Atoi(q.Get("issue"))
	if !watchable(kind) || e1 != nil || e2 != nil || e3 != nil || rev <= 0 || index < 0 || index >= 100 || issue < 0 || issue > 99999 || (kind == "magazines") != (issue > 0) {
		w.WriteHeader(422)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	page, err := s.collection(ctx, kind, true)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	for _, item := range page.Items {
		if m := item.Metadata; m != nil && m.Pending > 0 {
			w.WriteHeader(409)
			return
		}
	}
	db, err := s.progressStore()
	if err != nil {
		w.WriteHeader(503)
		return
	}
	state, failed, err := readWatches(ctx, db, kind)
	if err != nil || failed || state.Revision != rev || index >= len(state.Watches) {
		w.WriteHeader(409)
		return
	}
	watch := state.Watches[index]
	if watch.Identifier == "" || len(watch.Title) > 180 {
		w.WriteHeader(409)
		return
	}
	report := publicationReport(kind, state, page.Items, time.Now().UTC()).Items[index]
	target := contract.ShelfTarget{ProviderID: watchKey(kind, watch), Title: watch.Title, Lossless: watch.RequireLossless}
	if kind == "magazines" {
		label := "#" + strconv.Itoa(issue)
		if !slices.Contains(report.Gaps, label) {
			w.WriteHeader(409)
			return
		}
		target.Title += " " + label
		target.ProviderID += label
	} else if report.Missing != 1 && !(kind == "music" && watch.ReleaseGroup && report.Lossy == 1) {
		w.WriteHeader(409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(target)
}
