package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// A feed never selects a release. It only advances the next check on an
// existing search. Persist the IDs and affected jobs together, before any
// search runs, so replay cannot schedule another check after a restart.
type feedCursor struct {
	Quiet    int                 `json:"quiet,omitempty"`
	Next     time.Time           `json:"next"`
	Failures int                 `json:"failures,omitempty"`
	Seen     []string            `json:"seen,omitempty"`
	Status   contract.FeedStatus `json:"status"`
}

type feedScope struct{ source, kind string }

func (f feedScope) key() string { return f.source + "/" + f.kind }

const maxFeedKeys = acquisition.FeedPageLimit * acquisition.FeedPageSize
const maxFeeds = 24 // Twelve current connections, movie and TV categories.

func feedCandidate(r contract.Request, j fulfillmentJob, now time.Time) bool {
	return r.Status == "approved" && j.Display.Status == "monitoring" && j.Rule != nil && j.Selection == nil && j.PackTrial == "" && j.Searches > 0 &&
		(!j.Independent || r.Media.ReleaseDate != "" && r.Media.ReleaseDate <= now.UTC().Format(time.DateOnly))
}

func (st state) activeFeeds(now time.Time) map[string]feedScope {
	active := map[string]feedScope{}
	for r := range st.work() {
		j := st.Jobs[r.ID]
		if feedCandidate(r, j, now) {
			scope := feedScope{j.Rule.SourceBinding, r.Media.Kind}
			active[scope.key()] = scope
		}
	}
	return active
}

func (s *Service) dueFeed(now time.Time) (feedScope, feedCursor) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var selected feedScope
	var cursor feedCursor
	for key, scope := range s.state.activeFeeds(now) {
		c := s.state.Feeds[key]
		if c.Next.After(now) {
			continue
		}
		if selected.source == "" || c.Next.Before(cursor.Next) || c.Next.Equal(cursor.Next) && key < selected.key() {
			selected, cursor = scope, c
		}
	}
	return selected, cursor
}

type feedBatch struct {
	source string
	items  []acquisition.FeedNotice
	keys   []string
	gap    bool
}

func (s *Service) readFeed(ctx context.Context, scope feedScope, cursor feedCursor) (feedBatch, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var batch feedBatch
	seen := make(map[string]bool, len(cursor.Seen))
	for _, key := range cursor.Seen {
		seen[key] = true
	}
	received := map[string]bool{}
	for p := 0; p < acquisition.FeedPageLimit; p++ {
		q := acquisition.FeedQuery{SourceBinding: scope.source, Kind: scope.kind, Offset: p * acquisition.FeedPageSize}
		var page acquisition.FeedPage
		if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("feed"), "POST", q, &page); err != nil {
			return feedBatch{}, err
		}
		if page.Items == nil || len(page.Items) > acquisition.FeedPageSize || page.Source == "" || len(page.Source) > 100 {
			return feedBatch{}, failure(503, "Invalid feed page")
		}
		batch.source = page.Source
		overlap := false
		for _, item := range page.Items {
			if !validBinding.MatchString(item.Key) || item.Title == "" || len(item.Title) > 1200 || item.TMDBID < 0 {
				return feedBatch{}, failure(503, "Invalid feed item")
			}
			if received[item.Key] {
				continue
			}
			received[item.Key] = true
			batch.keys = append(batch.keys, item.Key)
			if seen[item.Key] {
				overlap = true
				continue
			}
			batch.items = append(batch.items, item)
		}
		// Only backfill to a previous checkpoint. On initial connection the
		// normal title searches already cover the existing catalog.
		if len(cursor.Seen) == 0 || overlap || !page.More {
			break
		}
		if p == acquisition.FeedPageLimit-1 {
			batch.gap = true
		}
	}
	for _, key := range cursor.Seen {
		if len(batch.keys) >= maxFeedKeys {
			break
		}
		if !received[key] {
			batch.keys = append(batch.keys, key)
		}
	}
	return batch, nil
}

// Use the same release prefixes as native acquisition, including optional
// series years. Only the normal preview can authorize a quality match.
func feedPrefixes(m contract.Media, pack bool) []string {
	title := medianame.Words(m.Title)
	if m.Kind == "movie" {
		return []string{title + " " + m.Year + " "}
	}
	code := fmt.Sprintf(" s%02d", m.SeasonNumber)
	if !pack {
		code += fmt.Sprintf("e%02d", m.EpisodeNumber)
	}
	if m.EpisodeEnd > 0 {
		// Feed titles are punctuation-normalized. Let an explicit range or
		// consecutive E labels wake the exact (un-normalized) release check.
		return []string{title + code + " ", title + " " + m.Year + code + " ", title + code + "e", title + " " + m.Year + code + "e"}
	}
	return []string{title + code + " ", title + " " + m.Year + code + " "}
}

func (s *Service) refreshFeed(ctx context.Context, now time.Time) error {
	if s.acquisition == nil || s.catalog == nil {
		return nil
	}
	now = now.UTC()
	scope, prior := s.dueFeed(now)
	if scope.source == "" {
		return nil
	}
	batch, err := s.readFeed(ctx, scope, prior)
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scope.key()
	active := s.state.activeFeeds(now)
	if _, ok := active[key]; !ok || !s.state.Feeds[key].Next.Equal(prior.Next) {
		return nil
	}
	next := s.state
	next.Feeds = maps.Clone(s.state.Feeds)
	if next.Feeds == nil {
		next.Feeds = map[string]feedCursor{}
	}
	// Retain checkpoints through short pauses. Never let edits accumulate
	// an unbounded list of obsolete connection revisions.
	if _, exists := next.Feeds[key]; !exists && len(next.Feeds) >= maxFeeds {
		var oldest string
		for k, v := range next.Feeds {
			if _, used := active[k]; used {
				continue
			}
			if oldest == "" || v.Next.Before(next.Feeds[oldest].Next) {
				oldest = k
			}
		}
		if oldest == "" {
			return nil
		}
		delete(next.Feeds, oldest)
	}
	current := feedCursor{Status: contract.FeedStatus{Source: prior.Status.Source, Kind: scope.kind, CheckedAt: now.Format(time.RFC3339)}}
	delay := 15 * time.Minute
	switch {
	case err != nil:
		current.Seen = prior.Seen
		current.Failures = min(3, prior.Failures+1)
		delay = 15 * time.Minute << (current.Failures - 1)
		current.Status.Problem = "Feed unavailable. Scheduled title searches continue."
	default:
		current.Seen = batch.keys
		delay, current.Quiet = feedInterval(prior.Quiet, len(batch.items), batch.gap)
		current.Status.Source = batch.source
		current.Status.NewReleases = len(batch.items)
		if batch.gap {
			current.Status.Problem = "Feed window exceeded. Scheduled searches cover older titles."
		}
		normalize := medianame.Words
		if scope.kind == "series" {
			normalize = medianame.EpisodeWords
		}
		for i := range batch.items {
			batch.items[i].Title = normalize(batch.items[i].Title)
		}
		if len(batch.items) > 0 {
			next.Jobs = maps.Clone(s.state.Jobs)
			for r := range s.state.work() {
				j := s.state.Jobs[r.ID]
				if !feedCandidate(r, j, now) || j.Rule.SourceBinding != scope.source || r.Media.Kind != scope.kind || !j.NextAttempt.After(now) || j.SearchFailures > 0 {
					continue
				}
				for _, prefix := range feedPrefixes(r.Media, j.PackGroup != "") {
					if slices.ContainsFunc(batch.items, func(n acquisition.FeedNotice) bool {
						return (n.TMDBID == 0 || n.TMDBID == r.Media.TMDBID) && strings.HasPrefix(n.Title, prefix)
					}) {
						j.NextAttempt = now
						updateJob(&j, "monitoring", "New release detected. Checking matches.")
						next.Jobs[r.ID] = j
						current.Status.Searches++
						break
					}
				}
			}
		}
	}
	current.Next = now.Add(delay + time.Duration(rand.IntN(60))*time.Second)
	current.Status.NextCheck = current.Next.Format(time.RFC3339)
	next.Feeds[key] = current
	return s.commit(next)
}

// One reader per discovery deployment, separate from the submission worker.
// A slow indexer cannot delay title searches or hold the service mutex.
func (s *Service) RunReleaseFeeds(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := s.refreshFeed(ctx, now); err != nil {
				slog.Warn("could not save release feed checkpoint")
			}
		}
	}
}

func validFeedState(feeds map[string]feedCursor) bool {
	if len(feeds) > maxFeeds {
		return false
	}
	for key, f := range feeds {
		source, kind, ok := strings.Cut(key, "/")
		if !ok || !validBinding.MatchString(source) || !validKind(kind) || f.Status.Kind != kind || len(f.Seen) > maxFeedKeys || f.Quiet < 0 || f.Quiet > 3 || f.Failures < 0 || f.Failures > 3 || f.Next.IsZero() || f.Status.NextCheck != f.Next.UTC().Format(time.RFC3339) {
			return false
		}
		if _, err := time.Parse(time.RFC3339, f.Status.CheckedAt); err != nil {
			return false
		}
		for _, id := range f.Seen {
			if !validBinding.MatchString(id) {
				return false
			}
		}
	}
	return true
}

func feedInterval(quiet, releases int, gap bool) (time.Duration, int) {
	if gap || releases >= acquisition.FeedPageSize {
		return 5 * time.Minute, 0
	}
	if releases > 0 {
		return 15 * time.Minute, 0
	}
	quiet = min(3, quiet+1)
	if quiet == 3 {
		return 30 * time.Minute, quiet
	}
	return 15 * time.Minute, quiet
}
