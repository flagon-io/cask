package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"math/rand/v2"

	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const maxMovieFollows = 50

// Keep room for retired titles even if the initial source fills Wanted.
const maxMovieHistory = 4 * maxListSize

// Known is cumulative. A list owner removing and re-adding a title must not
// undo an administrator's choice to exclude it or remove its monitor.
type movieFollow struct {
	RouteTag  string                         `json:"route_tag,omitempty"`
	ID        string                         `json:"id"`
	Revision  int                            `json:"revision"`
	Name      string                         `json:"name"`
	Selection contract.MovieMonitorSelection `json:"selection"`
	Known     []int                          `json:"known"`
	Checked   time.Time                      `json:"checked"`
	Next      time.Time                      `json:"next"`
	Added     int                            `json:"added"`
	Skipped   int                            `json:"skipped"`
	Waiting   int                            `json:"waiting"`
	Problem   string                         `json:"problem,omitempty"`
}

func (f movieFollow) display() contract.MovieFollow {
	in := f.Selection
	return contract.MovieFollow{
		ID: f.ID, Revision: f.Revision, Name: f.Name, Source: in.Source, SourceID: in.SourceID,
		AutoExtension: in.AutoExtension, MovieEdition: in.MovieEdition, Quality: in.Rule.Quality, Import: in.Rule.CopyToLibrary, MovieWindow: in.MovieWindow,
		CheckedAt: f.Checked.UTC().Format(time.RFC3339), NextCheck: f.Next.UTC().Format(time.RFC3339),
		Added: f.Added, Skipped: f.Skipped, Waiting: f.Waiting, Problem: f.Problem,
	}
}

func sameSubscription(a, b contract.MovieMonitorSelection) bool {
	return a.Source == b.Source && a.SourceID == b.SourceID && overlappingEditions(a.MovieEdition, b.MovieEdition)
}

func validMovieFollows(st state) bool {
	if len(st.MovieFollowing) > maxMovieFollows || len(st.MovieFollowing) > 0 && getRoute(st, "movie").Enabled {
		return false
	}
	ids := map[string]bool{}
	for i, f := range st.MovieFollowing {
		in := f.Selection
		if in.FutureRoute != nil || f.RouteTag != "" && !tagName.MatchString(f.RouteTag) || !ident.ValidV7(f.ID) || ids[f.ID] || f.Revision < 1 || f.Checked.IsZero() || f.Next.IsZero() || f.Known == nil || len(f.Known) > maxMovieHistory {
			return false
		}
		if (in.Source != "collection" && in.Source != "list") || in.SourceID < 1 || in.SourceID > 2147483647 || slices.ContainsFunc(st.MovieFollowing[:i], func(old movieFollow) bool { return sameSubscription(old.Selection, in) }) || !in.Follow || len(in.MovieIDs) != 0 || !validMovieSelection(in) {
			return false
		}
		ids[f.ID] = true
		seen := map[int]bool{}
		for _, m := range f.Known {
			if m < 1 || m > 2147483647 || seen[m] {
				return false
			}
			seen[m] = true
		}
	}
	return true
}

func (st *state) startMovieFollow(in contract.MovieMonitorSelection, source movieSource, now time.Time) (bool, error) {
	tag, err := st.reviewedRoute(in.FutureRoute, moviePolicy(in))
	if err != nil {
		return false, err
	}
	in.FutureRoute = nil
	in.MovieIDs = []int{}
	for _, f := range st.MovieFollowing {
		if sameSubscription(f.Selection, in) {
			// The persisted rule omits empty optional format lists. Treat a
			// retry with [] after restart like the same rule with nil.
			current, e1 := json.Marshal(f.Selection)
			requested, e2 := json.Marshal(in)
			if f.RouteTag != tag || e1 != nil || e2 != nil || !bytes.Equal(current, requested) {
				return false, failure(409, "Already following this source with another rule. Stop following it in Wanted before changing the rule.")
			}
			return false, nil
		}
	}
	if len(st.MovieFollowing) >= maxMovieFollows {
		return false, failure(409, "Already following 50 movie lists and collections")
	}
	id, err := ident.NewV7()
	if err != nil {
		return false, failure(503, "Could not assign a subscription ID")
	}
	f := movieFollow{RouteTag: tag, ID: id, Revision: 1, Name: source.name, Selection: in, Known: []int{}, Checked: now, Next: now.Add(24 * time.Hour)}
	for _, m := range source.films {
		if m.Kind == "movie" {
			f.Known = append(f.Known, m.TMDBID)
		}
	}
	st.MovieFollowing = append(slices.Clone(st.MovieFollowing), f)
	return true, nil
}

func (s *Service) changeMovieFollowLocked(i int, in contract.MonitorWrite) (contract.MonitorResult, error) {
	next := s.state
	f := next.MovieFollowing[i]
	if f.Revision != in.Revision {
		return contract.MonitorResult{}, failure(412, "Subscription changed. Refresh before continuing.")
	}
	next.MovieFollowing = slices.Clone(next.MovieFollowing)
	if in.Action == "unfollow" {
		next.MovieFollowing = slices.Delete(next.MovieFollowing, i, i+1)
	} else {
		f.Next = time.Now().UTC()
		f.Revision++
		next.MovieFollowing[i] = f
	}
	return contract.MonitorResult{Count: 1}, s.commit(next)
}

// Check one source per tick. No lock is held across provider or service calls.
func (s *Service) syncMovieFollow(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	var prior movieFollow
	for _, f := range s.state.MovieFollowing {
		if !f.Next.After(now) && (prior.ID == "" || f.Next.Before(prior.Next)) {
			prior = f
		}
	}
	s.mu.Unlock()
	if prior.ID == "" {
		return nil
	}
	in := prior.Selection
	source, err := s.selectionMovies(ctx, in)
	var candidates []movieCandidate
	waiting := 0
	problem := "Could not refresh the TMDB source. Check its visibility and size limit (5,000 entries)."
	if err == nil {
		known := make(map[int]bool, len(prior.Known))
		for _, id := range prior.Known {
			known[id] = true
		}
		wanted := map[int]bool{}
		for _, m := range source.films {
			if m.Kind != "movie" || known[m.TMDBID] {
				continue
			}
			if !movieYear.MatchString(m.Year) {
				waiting++
				continue
			}
			wanted[m.TMDBID] = true
		}
		problem = "Could not verify the download rule, filenames or library. Review transfer settings and inventory."
		candidates, err = s.movieCandidates(ctx, in, source.films, wanted)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	i := slices.IndexFunc(s.state.MovieFollowing, func(f movieFollow) bool { return f.ID == prior.ID && f.Revision == prior.Revision })
	if i < 0 {
		return nil
	}
	next := s.state
	f := prior
	f.Revision++
	f.Checked = now.UTC()
	f.Next = f.Checked.Add(24 * time.Hour)
	f.Problem = ""
	f.Added, f.Skipped, f.Waiting = 0, 0, 0
	if err == nil && f.RouteTag != "" {
		policy, status := next.futurePolicy(f.RouteTag, moviePolicy(in), nil)
		if status.Problem != "" {
			problem = status.Problem
			err = failure(409, problem)
		} else {
			in.Rule = policy.Rule
			for i := range candidates {
				candidates[i].record.Tags = []string{f.RouteTag}
				candidates[i].record.TagRevision = 1
			}
		}
	}
	if err == nil && len(f.Known)+len(candidates) > maxMovieHistory {
		problem = "Subscription history is full. Stop following and review the source again."
		err = failure(409, problem)
	}
	if err == nil {
		var result contract.MonitorResult
		result, err = next.addMovieCandidates(candidates, in, true)
		if err == nil {
			f.Name = source.name
			f.Added, f.Skipped, f.Waiting = result.Count, len(candidates)-result.Count, waiting
			f.Known = slices.Clone(f.Known)
			for _, c := range candidates {
				f.Known = append(f.Known, c.record.Media.TMDBID)
			}
		} else {
			problem = "Could not add all new movies. Check space in Wanted."
		}
	}
	if err != nil {
		// appendMonitors may have staged a prefix before hitting the limit.
		next = s.state
		f.Problem = problem
		f.Next = f.Checked.Add(time.Hour + time.Duration(rand.IntN(600))*time.Second)
	}
	next.MovieFollowing = slices.Clone(next.MovieFollowing)
	next.MovieFollowing[i] = f
	return s.commit(next)
}
