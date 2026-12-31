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
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// During repair exactly one reviewed edition may be absent. A new cut,
// a duplicated label or an unrelated replacement invalidates the group.
func (m savedMatch) matchesEditions(item contract.Item, missing string) bool {
	want := len(m.EditionKeys)
	if missing != "" {
		if _, ok := m.EditionKeys[missing]; !ok {
			return false
		}
		want--
	}
	if item.FileCount == nil || *item.FileCount != want || len(item.EditionKeys) != want {
		return false
	}
	for cut, key := range item.EditionKeys {
		pair := m.EditionKeys[cut]
		if cut == missing || key == "" || key != pair[0] && key != pair[1] {
			return false
		}
	}
	return true
}

func linkedMovieKey(item *contract.Item, cut string) string {
	if item == nil {
		return ""
	}
	if item.MovieKey != "" {
		return item.MovieKey
	}
	return item.EditionKeys[cut]
}

func (m savedMatch) moviePair(cut string) [2]string {
	if len(m.EditionKeys) > 0 {
		return m.EditionKeys[cut]
	}
	return m.MovieKeys
}

// Only a unique, manually matched movie can participate. Discovery verifies
// both receipts before and after this request and owns the filesystem swap.
func linkedMovie(data snapshot, id int) *contract.Item {
	item := uniqueLocalMovie(data, id)
	if item == nil || item.MatchToken == "" || item.LocalTitle == "" {
		return nil
	}
	return item
}

func uniqueLocalMovie(data snapshot, id int) *contract.Item {
	var found *contract.Item
	for i := range data.items {
		v := &data.items[i]
		if v.Kind != "movie" || v.SourceID != localID || v.TMDBID != id {
			continue
		}
		if found != nil {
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
		if d.Decode(&in) != nil || in.RecoveryProof != "" && (in.RestoreItemID == "" || !digest.MatchString(in.RecoveryProof)) || d.Decode(new(any)) != io.EOF || !medianame.ValidEdition("movie", in.MovieEdition) || in.TMDBID < 1 || in.TMDBID > 2147483647 || !digest.MatchString(in.Current) || !digest.MatchString(in.Next) || in.RestoreItemID == "" && in.Current == in.Next || in.RestoreItemID != "" && !matchKey.MatchString(in.RestoreItemID) {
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
		if linkedMovieKey(item, in.MovieEdition) != in.Current {
			return 412
		}
		if upgradeAvailability(data, q).Items[0].State != "upgrade_clear" {
			return 409
		}
		id = item.ID
	} else {
		// Before a first exchange the saved match holds the original file
		// anchor. Only accept the exact key returned during fresh review.
		// Subsequent exchanges require one of the recorded file keys.
		prior := saved[id]
		pair := prior.moviePair(in.MovieEdition)
		initial := pair == [2]string{} && len(prior.EditionKeys) == 0 && in.RecoveryProof == matchDigest(id, prior.Anchor, in.Current)
		if prior.Kind != "movie" || prior.TMDBID != in.TMDBID || (!initial && pair[0] != in.Current && pair[1] != in.Current) {
			return 412
		}
		siblings := false
		for _, v := range data.items {
			if v.ID == id {
				if len(prior.EditionKeys) == 0 || in.MovieEdition == "" || v.MatchToken == "" || !prior.matchesEditions(v, in.MovieEdition) {
					return 409
				}
				siblings = true
			}
		}
		if len(prior.EditionKeys) > 0 && !siblings {
			return 409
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
	pair := m.moviePair(in.MovieEdition)
	if pair == [2]string{in.Current, in.Next} || pair == [2]string{in.Next, in.Current} {
		return 200
	}
	rev, err := ident.NewV7()
	if err != nil {
		return 503
	}
	m.Revision = rev
	if len(m.EditionKeys) > 0 {
		m.EditionKeys = maps.Clone(m.EditionKeys)
		m.EditionKeys[in.MovieEdition] = [2]string{in.Current, in.Next}
	} else {
		m.MovieKeys = [2]string{in.Current, in.Next}
	}
	next := maps.Clone(saved)
	next[id] = m
	return s.publishMatches(ctx, next)
}
