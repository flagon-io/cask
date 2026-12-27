package catalog

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Only a unique, manually matched movie can participate. Discovery verifies
// both receipts before and after this request and owns the filesystem swap.
func linkedMovie(data snapshot, id int) *contract.Item {
	var found *contract.Item
	for i := range data.items {
		v := &data.items[i]
		if v.Kind != "movie" || v.SourceID != localID || v.TMDBID != id {
			continue
		}
		if found != nil || v.MatchToken == "" || v.LocalTitle == "" || v.MovieKey == "" {
			return nil
		}
		found = v
	}
	return found
}

func (s *Service) registerMovieExchange(mux *http.ServeMux, token string) {
	mux.Handle("PUT /v1/availability/movie-exchange", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.MovieExchange
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.TMDBID < 1 || in.TMDBID > 2147483647 || !digest.MatchString(in.Current) || !digest.MatchString(in.Next) || in.RestoreItemID == "" && in.Current == in.Next || in.RestoreItemID != "" && !matchKey.MatchString(in.RestoreItemID) {
			w.WriteHeader(400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		status := s.prepareMovieExchange(ctx, in)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status == 200 {
			io.WriteString(w, "{}")
		}
	})))
}

// Persist both possible outcomes before exchange. A crash, failed swap or
// retry leaves the current match intact. Each later swap replaces the pair.
func (s *Service) prepareMovieExchange(ctx context.Context, in contract.MovieExchange) int {
	if s.library == "" || s.configPath == "" {
		return 503
	}
	if !s.matchMu.TryLock() {
		return 409
	}
	defer s.matchMu.Unlock()
	s.mu.Lock()
	cfg, generation := s.config, s.generation
	s.mu.Unlock()
	data := s.scan(ctx, cfg)
	s.mu.Lock()
	changed := generation != s.generation
	saved := s.matches
	s.mu.Unlock()
	if changed || ctx.Err() != nil {
		return 503
	}
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: in.TMDBID}}}
	id := in.RestoreItemID
	if id == "" {
		item := linkedMovie(data, in.TMDBID)
		if item == nil || item.MovieKey != in.Current {
			return 412
		}
		if upgradeAvailability(data, q).Items[0].State != "upgrade_clear" {
			return 409
		}
		id = item.ID
	} else {
		// A missing file cannot supply a live match. Require a prior approved
		// exchange for this exact item, and no claim on the folder or title.
		prior := saved[id]
		if prior.Kind != "movie" || prior.TMDBID != in.TMDBID || (prior.MovieKeys[0] != in.Current && prior.MovieKeys[1] != in.Current) {
			return 412
		}
		for _, v := range data.items {
			if v.ID == id {
				return 409
			}
		}
		if matchAvailability(data, q, true).Items[0].State != "no_match" {
			return 409
		}
		// Restoring a hardlink normally recreates the very same inode.
		if in.Current == in.Next {
			return 200
		}
	}
	m := saved[id]
	if m.MovieKeys == [2]string{in.Current, in.Next} || m.MovieKeys == [2]string{in.Next, in.Current} {
		return 200
	}
	rev, err := ident.NewV7()
	if err != nil {
		return 503
	}
	m.Revision = rev
	m.MovieKeys = [2]string{in.Current, in.Next}
	next := maps.Clone(saved)
	next[id] = m
	return s.publishMatches(ctx, next)
}
