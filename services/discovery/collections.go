package discovery

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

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
	if err := s.provider.get(ctx, s.token(), s.provider.base.JoinPath("collection", strconv.Itoa(id)), &raw); err != nil {
		return out, err
	}
	if raw.ID != id || strings.TrimSpace(raw.Name) == "" || raw.Parts == nil || len(raw.Parts) > maxCollectionSize {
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
		s.enrich(ctx, films)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range films {
		m.RequestBlocked = s.state.blocks(m)
		m.RequestStatus = movieStatus(s.state, m)
		out.Items = append(out.Items, contract.CollectionMovie{Media: m, Monitored: monitorsTitle(s.state, m)})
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
	if len(in.MovieIDs) < 1 || len(in.MovieIDs) > maxCollectionSize {
		return out, failure(400, "Select 1 to 500 movies")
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
	for _, m := range films {
		if next.blocks(m) || m.Availability == "on_server" || m.Availability == "managed" || movieStatus(next, m) != "" || monitorsTitle(next, m) {
			out.Skipped = append(out.Skipped, m.TMDBID)
			continue
		}
		item, err := stageRequest(&next, a, m, policy, nil, in.SubtitleRequirements, quality)
		if err != nil {
			return contract.CollectionResult{}, err
		}
		out.Created = append(out.Created, item)
	}
	if len(out.Created) > 0 {
		if err := s.commit(next); err != nil {
			return contract.CollectionResult{}, err
		}
	}
	return out, nil
}
