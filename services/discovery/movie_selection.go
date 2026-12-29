package discovery

import (
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type movieSource struct {
	name  string
	films []contract.Media
}

func (s *Service) selectionMovies(ctx context.Context, in contract.MovieMonitorSelection) (movieSource, error) {
	switch in.Source {
	case "list":
		list, err := s.publicList(ctx, in.SourceID)
		return movieSource{list.Name, list.Items}, err
	case "collection":
		list, err := s.collection(ctx, in.SourceID)
		if err != nil {
			return movieSource{}, err
		}
		out := movieSource{name: list.Name}
		for _, item := range list.Items {
			out.films = append(out.films, item.Media)
		}
		return out, nil
	default:
		return movieSource{}, failure(400, "Choose a TMDB list or collection")
	}
}

func moviePolicy(in contract.MovieMonitorSelection) monitorPolicy {
	return monitorPolicy{AutoExtension: in.AutoExtension, Rule: in.Rule, Upgrade: in.Upgrade, UpgradeScore: in.UpgradeScore, AutoReplace: in.AutoReplace}
}
func validMovieSelection(in contract.MovieMonitorSelection) bool {
	return medianame.ValidEdition("movie", in.MovieEdition) && moviePolicy(in).valid() && validWindow("movie", in.MovieWindow) &&
		(in.FilenameTemplate == "" || in.Rule.CopyToLibrary && processing.ValidTemplate(in.FilenameTemplate, false))
}

// Check all catalog batches before taking the state lock.
// Never treat a missing, unknown or reordered result as an absent movie.
type movieCandidate struct {
	record  monitorRecord
	covered bool
}

func (s *Service) movieCandidates(ctx context.Context, in contract.MovieMonitorSelection, films []contract.Media, wanted map[int]bool) ([]movieCandidate, error) {
	var targets []movieCandidate
	var query catalog.AvailabilityQuery
	for _, film := range films {
		if film.Kind != "movie" || !wanted[film.TMDBID] {
			continue
		}
		delete(wanted, film.TMDBID)
		m := bookmark(film)
		m.MovieEdition = in.MovieEdition
		if !movieYear.MatchString(m.Year) {
			return nil, failure(409, "Only movies with a premiere year can be monitored")
		}
		if in.FilenameTemplate != "" {
			check := processing.Movie{MovieEdition: m.MovieEdition, FilenameTemplate: in.FilenameTemplate, Title: m.Title, Year: m.Year, TMDBID: m.TMDBID}
			if _, _, err := check.PreviewName(); err != nil {
				return nil, failure(400, "The filename template cannot be used for every selected movie")
			}
			m.FilenameTemplate = in.FilenameTemplate
		}
		if in.MovieWindow != nil {
			// Original premiere dates cannot stand in for regional dates.
			m.MovieWindow = in.MovieWindow
			m.ReleaseDate = ""
		}
		targets = append(targets, movieCandidate{record: monitorRecord{Media: m}})
		query.Items = append(query.Items, mediaIdentity(m))
	}

	if len(wanted) > 0 {
		return nil, failure(409, "The selection changed. Refresh and choose movies again.")
	}
	if err := s.checkMonitorRule(ctx, in.Rule); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}
	unavailable := failure(503, "Could not verify every movie against the library. Try again.")
	if s.catalog == nil {
		return nil, unavailable
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	// The catalog accepts up to 500 identities per request. Preserve the
	// provider order and discard every staged match on a late failure.
	offset := 0
	for batch := range slices.Chunk(query.Items, 500) {
		var matches catalog.AvailabilityResult
		if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", catalog.AvailabilityQuery{Items: batch}, &matches) != nil || len(matches.Items) != len(batch) {
			return nil, unavailable
		}

		for i, match := range matches.Items {
			if match.MediaIdentity != batch[i] {
				return nil, unavailable
			}
			switch match.State {
			case "managed", "on_server":
				targets[offset+i].covered = true
			case "no_match":
			default:
				return nil, unavailable
			}
		}
		offset += len(batch)
	}
	return targets, nil
}

// Explicit selections fail together. A daily check records conflicts as
// skipped and continues with other eligible additions.
func (st *state) addMovieCandidates(candidates []movieCandidate, in contract.MovieMonitorSelection, scheduled bool) (contract.MonitorResult, error) {
	var targets []monitorRecord
	for _, candidate := range candidates {
		m := candidate.record.Media
		if monitorsTitle(*st, m) {
			if !scheduled {
				for _, old := range st.Monitors {
					if overlapsTitle(old.Media, m) && old.Media.MovieEdition != m.MovieEdition {
						return contract.MonitorResult{}, failure(409, "A selected movie has a different edition in Wanted.")
					}
				}
			}
			continue
		}
		if candidate.covered || st.blocks(m) || movieStatus(*st, m) != "" {
			if scheduled {
				continue
			}
			return contract.MonitorResult{}, failure(409, "Remove "+m.Title+" from the selection. It is already covered or blocked.")
		}
		targets = append(targets, candidate.record)
	}
	if len(targets) == 0 {
		return contract.MonitorResult{}, nil
	}
	return appendMonitors(st, targets, moviePolicy(in))
}

func (s *Service) monitorMovies(ctx context.Context, in contract.MovieMonitorSelection) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if in.FutureRoute != nil && !in.Follow {
		return none, failure(400, "Enable a movie subscription before choosing a future route")
	}
	if !validMovieSelection(in) {
		return none, failure(400, "Check the movie rule, release window and filename template")
	}
	if len(in.MovieIDs) == 0 && !in.Follow || len(in.MovieIDs) > maxListSize || in.Source == "collection" && len(in.MovieIDs) > maxCollectionSize {
		return none, failure(400, "Choose up to 1,000 list movies or 500 collection movies, or follow future additions")
	}
	wanted := map[int]bool{}
	for _, id := range in.MovieIDs {
		if id < 1 || id > 2147483647 || wanted[id] {
			return none, failure(400, "Select unique movie IDs")
		}
		wanted[id] = true
	}
	source, err := s.selectionMovies(ctx, in)
	if err != nil {
		return none, err
	}

	candidates, err := s.movieCandidates(ctx, in, source.films, wanted)
	if err != nil {
		return none, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if getRoute(s.state, "movie").Enabled {
		return none, failure(409, "Disable movie delegation first")
	}
	next := s.state
	subscribed := false
	if in.Follow {
		subscribed, err = next.startMovieFollow(in, source, time.Now().UTC())
		if err != nil {
			return none, err
		}
	}
	result, err := next.addMovieCandidates(candidates, in, false)
	if err != nil || result.Count == 0 && !subscribed {
		return result, err
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return result, nil
}
