package discovery

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validFollow(f *contract.FollowedList) bool {
	if f == nil {
		return true
	}
	_, e1 := time.Parse(time.RFC3339, f.Checked)
	_, e2 := time.Parse(time.RFC3339, f.Next)
	if e1 != nil || e2 != nil || f.ListID < 1 || f.ListID > 2147483647 || f.Baseline == nil || len(f.Baseline) > maxListSize {
		return false
	}
	seen := map[contract.WatchlistKey]bool{}
	for _, k := range f.Baseline {
		if seen[k] || !validKind(k.Kind) || k.TMDBID < 1 || k.TMDBID > 2147483647 {
			return false
		}
		seen[k] = true
	}
	return true
}

func baseline(source contract.ListPreview, now time.Time) *contract.FollowedList {
	f := &contract.FollowedList{ListID: source.ListID, Name: source.Name, Checked: now.UTC().Format(time.RFC3339), Next: now.UTC().Add(24 * time.Hour).Format(time.RFC3339), Baseline: []contract.WatchlistKey{}}
	for _, m := range source.Items {
		f.Baseline = append(f.Baseline, keyOf(m))
	}
	return f
}

func (s *Service) followList(ctx context.Context, a actor, in contract.WatchlistFollow, now time.Time) (contract.Watchlist, error) {
	var none contract.Watchlist
	if in.Revision < 0 || in.ListID < 0 || in.ListID > 2147483647 {
		return none, failure(400, "Invalid list or watchlist revision")
	}
	var follow *contract.FollowedList
	for {
		s.mu.Lock()
		current, ok := s.state.Watchlists[a.subject]
		if !ok {
			current.Items = []contract.Media{}
		}
		id := 0
		if current.Following != nil {
			id = current.Following.ListID
		}
		if id == in.ListID {
			s.mu.Unlock()
			return current, nil
		}
		if current.Revision != in.Revision {
			s.mu.Unlock()
			return none, failure(409, "Your watchlist changed. Refresh and try again.")
		}
		if id != 0 && in.ListID != 0 {
			s.mu.Unlock()
			return none, failure(409, "Stop following your current list first.")
		}
		if in.ListID > 0 && follow == nil {
			s.mu.Unlock()
			source, err := s.publicList(ctx, in.ListID)
			if err != nil {
				return none, err
			}
			follow = baseline(source, now)
			continue
		}
		defer s.mu.Unlock()
		current.Following = follow
		return s.saveWatchlistLocked(a.subject, current, follow != nil)
	}
}

// Walk one overdue owner per tick, oldest first. A concurrent edit, including
// stopping the subscription, supersedes the worker's fetch.
func (s *Service) syncWatchlist(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	var owner string
	var prior contract.Watchlist
	var oldest time.Time
	for subject, list := range s.state.Watchlists {
		if list.Following == nil {
			continue
		}
		due, err := time.Parse(time.RFC3339, list.Following.Next)
		if err == nil && !due.After(now) && (owner == "" || due.Before(oldest)) {
			owner, prior, oldest = subject, list, due
		}
	}
	s.mu.Unlock()
	if owner == "" {
		return nil
	}
	source, err := s.publicList(ctx, prior.Following.ListID)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Watchlists[owner]
	if current.Revision != prior.Revision || current.Following != prior.Following {
		return nil
	}
	retry := func(problem string) error {
		f := *prior.Following
		f.Problem = problem
		f.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(600))*time.Second).Format(time.RFC3339)
		current.Following = &f
		_, err := s.saveWatchlistLocked(owner, current, false)
		return err
	}
	if err != nil {
		return retry("Could not read the list. Check that it is public and has at most 5,000 entries across 250 pages.")
	}
	var add []contract.Media
	known := make(map[contract.WatchlistKey]bool, len(prior.Following.Baseline))
	for _, k := range prior.Following.Baseline {
		known[k] = true
	}
	for _, m := range source.Items {
		if !known[keyOf(m)] && !slices.ContainsFunc(current.Items, func(saved contract.Media) bool { return keyOf(saved) == keyOf(m) }) {
			add = append(add, m)
		}
	}
	if len(add)+len(current.Items) > 100 {
		return retry("Not enough room. Remove bookmarks to resume daily imports.")
	}
	next := current
	next.Following = baseline(source, now)
	if len(add) > 0 {
		next.Items = append(add, current.Items...)
	}
	_, err = s.saveWatchlistLocked(owner, next, true)
	if problem, ok := err.(serviceError); ok && problem.status == 409 {
		return retry("Watchlist storage is full. Contact your administrator.")
	}
	return err
}

func (s *Service) RunWatchlists(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := s.syncWatchlist(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("watchlist sync could not be persisted")
			}
			if err := s.syncAccountWatchlist(ctx, now.UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("account watchlist sync could not be persisted")
			}
		}
	}
}
