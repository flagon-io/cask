package discovery

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Build once per source instead of scanning all requests and monitors for
// every film while holding the discovery lock.
func (st *state) activeMovies() map[int]string {
	out := map[int]string{}
	for i := range st.Requests {
		r := &st.Requests[i]
		if r.Media.Kind == "movie" && (r.Status == "pending" || r.Status == "approved") {
			out[r.Media.TMDBID] = r.Status
		}
	}
	return out
}

type movieEditions map[int][]string

func (st *state) movieEditions() movieEditions {
	out := movieEditions{}
	for i := range st.Monitors {
		m := &st.Monitors[i].Media
		if m.Kind == "movie" {
			out[m.TMDBID] = append(out[m.TMDBID], m.MovieEdition)
		}
	}
	return out
}
func (index movieEditions) overlap(m contract.Media) (string, bool) {
	for _, edition := range index[m.TMDBID] {
		if overlappingEditions(edition, m.MovieEdition) {
			return edition, true
		}
	}
	return "", false
}

func movieStatus(st state, media contract.Media) string {
	for _, r := range st.Requests {
		if sameTitle(r.Media, media) && (r.Status == "pending" || r.Status == "approved") {
			return r.Status
		}
	}
	return ""
}
func (s *Service) collection(ctx context.Context, id int) (contract.Collection, error) {
	var out contract.Collection
	if id < 1 || id > 2147483647 {
		return out, failure(400, "Invalid collection")
	}
	var raw struct {
		ID    int
		Name  string
		Parts []tmdbMedia
	}
	if err := s.provider.getLimited(ctx, s.token(), s.provider.base.JoinPath("collection", strconv.Itoa(id)), &raw, contract.MaxMovieSourceBytes); err != nil {
		return out, err
	}
	if raw.ID != id || strings.TrimSpace(raw.Name) == "" || raw.Parts == nil || len(raw.Parts) > maxListSize {
		return out, failure(503, "Invalid or oversized movie collection")
	}
	out.ID = id
	out.Name = shorten(raw.Name, 180)
	out.Items = []contract.CollectionMovie{}
	seen := map[int]bool{}
	var films []contract.Media
	for _, part := range raw.Parts {
		m, ok := part.media("movie")
		if !ok || m.TMDBID > 2147483647 || seen[m.TMDBID] {
			continue
		}
		seen[m.TMDBID] = true
		m.Overview = ""
		m.BackdropURL = ""
		films = append(films, m)
	}
	slices.SortStableFunc(films, func(a, b contract.Media) int {
		if a.ReleaseDate == "" && b.ReleaseDate != "" {
			return 1
		}
		if b.ReleaseDate == "" && a.ReleaseDate != "" {
			return -1
		}
		return strings.Compare(a.ReleaseDate, b.ReleaseDate)
	})
	if canViewCatalog(ctx) {
		lookup, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		for batch := range slices.Chunk(films, 500) {
			s.enrich(lookup, batch)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status, existing := s.state.activeMovies(), s.state.movieEditions()
	for _, m := range films {
		m.RequestBlocked = s.state.blocks(m)
		m.RequestStatus = status[m.TMDBID]
		out.Items = append(out.Items, contract.CollectionMovie{Media: m, Monitored: len(existing[m.TMDBID]) > 0})
	}
	return out, nil
}

// Verify membership again at submission. All new requests, jobs and events
// commit together. Retrying a selection skips titles already handled.
func (s *Service) requestCollection(ctx context.Context, a actor, id int, in contract.CollectionSelection) (contract.CollectionResult, error) {
	out := contract.CollectionResult{Created: []contract.Request{}, Skipped: []int{}}
	if !s.canRequestQuality(a, in.RequestQuality) {
		return out, failure(403, "Requests are disabled for this account")
	}
	if !validSubtitleRequirements(in.SubtitleRequirements) {
		return out, failure(400, "Choose up to five distinct subtitle requirements.")
	}
	selected := map[int]bool{}
	if len(in.MovieIDs) < 1 || len(in.MovieIDs) > maxListSize {
		return out, failure(400, "Select 1 to 5,000 movies")
	}
	for _, n := range in.MovieIDs {
		if n < 1 || n > 2147483647 || selected[n] {
			return out, failure(400, "Select unique movies")
		}
		selected[n] = true
	}
	list, err := s.collection(ctx, id)
	if err != nil {
		return out, err
	}
	var films []contract.Media
	for _, film := range list.Items {
		if selected[film.Media.TMDBID] {
			films = append(films, film.Media)
		}
	}
	if len(films) != len(in.MovieIDs) {
		return out, failure(409, "The collection changed. Check your selection again.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	policy, quality := s.qualityPolicyLocked(a, in.RequestQuality)
	if policy == requestsDisabled {
		return out, failure(403, "Requests are disabled for this account")
	}
	next := s.state
	batch := beginRequests(&next, a, policy)
	status, existing := next.activeMovies(), next.movieEditions()
	for _, m := range films {
		if next.blocks(m) || m.Availability == "on_server" || m.Availability == "managed" || status[m.TMDBID] != "" || len(existing[m.TMDBID]) > 0 {
			out.Skipped = append(out.Skipped, m.TMDBID)
			continue
		}
		item, err := batch.add(m, nil, in.SubtitleRequirements, quality)
		if err != nil {
			return contract.CollectionResult{}, err
		}
		out.Created = append(out.Created, item)
	}
	if len(out.Created) > 0 {
		if encoded, err := json.Marshal(out); err != nil || len(encoded)+1 > contract.MaxMovieSourceBytes {
			return contract.CollectionResult{}, failure(409, "The selection is too large to return. Choose fewer films.")
		}
		if err := ctx.Err(); err != nil {
			return contract.CollectionResult{}, err
		}
		if err := s.commit(next); err != nil {
			return contract.CollectionResult{}, err
		}
	}
	return out, nil
}
