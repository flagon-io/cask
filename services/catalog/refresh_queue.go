package catalog

import (
	"context"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// A worker may only finish the exact scheduled check it read. Manual changes
// rotate the revision, and deferrals move the deadline.
func (m savedMatch) queueToken() string {
	return matchDigest("scheduled", m.Revision, m.Plan.Next.UTC().Format(time.RFC3339Nano))
}
func (m savedMatch) due(e contract.LocalMatchChange, now time.Time) bool {
	return m.Plan != nil && !m.Plan.Next.After(now) && m.Kind == e.Kind && m.TMDBID == e.TMDBID && e.Token == m.queueToken()
}

func (s *Service) dueMatch(now time.Time) contract.LocalMatchChange {
	s.mu.Lock()
	saved := s.matches
	s.mu.Unlock()
	var id string
	var first savedMatch
	for k, m := range saved {
		if m.Plan == nil || m.Plan.Next.After(now) {
			continue
		}
		if id == "" || m.Plan.Next.Before(first.Plan.Next) || m.Plan.Next.Equal(first.Plan.Next) && k < id {
			id, first = k, m
		}
	}
	if id == "" {
		return contract.LocalMatchChange{}
	}
	return contract.LocalMatchChange{Refresh: true, ItemID: id, Kind: first.Kind, TMDBID: first.TMDBID, Token: first.queueToken()}
}

func (s *Service) deferMatch(ctx context.Context, e contract.LocalMatchChange, now time.Time) int {
	if !s.matchMu.TryLock() {
		return 409
	}
	defer s.matchMu.Unlock()
	s.mu.Lock()
	saved := s.matches
	s.mu.Unlock()
	m := saved[e.ItemID]
	// The original write may have succeeded despite a lost response.
	if !m.due(e, now) {
		return 200
	}
	plan := *m.Plan
	plan.Retrying = true
	plan.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(300))*time.Second)
	m.Plan = &plan
	next := maps.Clone(saved)
	next[e.ItemID] = m
	return s.publishMatches(ctx, next)
}

func (s *Service) registerRefreshQueue(mux *http.ServeMux, token string) {
	mux.Handle("GET /v1/library/refresh/due", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.dueMatch(time.Now().UTC()))
	})))
	mux.Handle("POST /v1/library/refresh/defer", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e contract.LocalMatchChange
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&e) != nil || !matchKey.MatchString(e.ItemID) || !digest.MatchString(e.Token) {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(s.deferMatch(r.Context(), e, time.Now().UTC()))
		_, _ = w.Write([]byte("{}"))
	})))
}
