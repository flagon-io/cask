package discovery

import (
	"context"
	"fmt"
	"iter"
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
	IRCSeen []string `json:"irc_seen,omitempty"`
	// Keep Seen at the last completed checkpoint until the gap is closed.
	// Pending holds opaque IDs already processed in the current backfill.
	Pending  []string            `json:"pending,omitempty"`
	Quiet    int                 `json:"quiet,omitempty"`
	Next     time.Time           `json:"next"`
	Failures int                 `json:"failures,omitempty"`
	Seen     []string            `json:"seen,omitempty"`
	Status   contract.FeedStatus `json:"status"`
}

type feedScope struct{ source, kind string }

func (f feedScope) key() string { return f.source + "/" + f.kind }

const maxFeedKeys = acquisition.MaxFeedPages * acquisition.FeedPageSize
const maxFeeds = 24 // Twelve current connections, movie and TV categories.

func feedCandidate(r contract.Request, j fulfillmentJob, now time.Time) bool {
	// Installing a fallback resets Searches for the next upgrade cycle.
	// Keep watching during the delay before its first scheduled search.
	watching := j.Searches > 0 || j.Upgrade && j.Installed != nil
	return r.Status == "approved" && j.Display.Status == "monitoring" && !j.Display.ReleaseHold && j.Rule != nil && j.Selection == nil && j.PackTrial == "" && watching &&
		(!j.Independent || released(r.Media, now))
}

func (st state) activeFeeds(now time.Time) map[string]feedScope {
	active := map[string]feedScope{}
	for r := range st.work() {
		j := st.Jobs[r.ID]
		if feedCandidate(r, j, now) {
			scope := feedScope{j.Rule.SourceBinding, r.Media.Kind}
			active[scope.key()] = scope
			for _, source := range j.Rule.AdditionalSources {
				extra := feedScope{source.Binding, r.Media.Kind}
				active[extra.key()] = extra
			}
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
		if c.Status.Policy.Paused || c.Next.After(now) {
			continue
		}
		if selected.source == "" || c.Next.Before(cursor.Next) || c.Next.Equal(cursor.Next) && key < selected.key() {
			selected, cursor = scope, c
		}
	}
	return selected, cursor
}

type feedBatch struct {
	budgetReset  time.Time
	pages, limit int
	resumePage   int
	pending      []string
	source       string
	items        []acquisition.FeedNotice
	keys         []string
	gap          bool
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
	start := max(0, cursor.Status.ResumePage-1)
	if start > 0 {
		batch.keys = slices.Clone(cursor.Pending)
		for _, key := range batch.keys {
			received[key] = true
		}
	}
	var resume bool
	for p := 0; p < acquisition.MaxFeedPages; p++ {
		q := acquisition.FeedQuery{SourceBinding: scope.source, Kind: scope.kind, Offset: (start + p) * acquisition.FeedPageSize}
		var page acquisition.FeedPage
		if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("feed"), "POST", q, &page); err != nil {
			return feedBatch{}, err
		}
		if page.BudgetResetsAt != "" {
			at, err := time.Parse(time.RFC3339, page.BudgetResetsAt)
			if err != nil || at.IsZero() || len(page.Items) > 0 || page.More || page.Source == "" || len(page.Source) > 100 {
				return feedBatch{}, failure(503, "Invalid feed budget response")
			}
			// An incomplete window may not wake jobs or advance a checkpoint.
			return feedBatch{budgetReset: at, source: page.Source}, nil
		}
		if page.Items == nil || len(page.Items) > acquisition.FeedPageSize || page.Source == "" || len(page.Source) > 100 {
			return feedBatch{}, failure(503, "Invalid feed page")
		}
		if page.PageLimit == 0 {
			page.PageLimit = acquisition.FeedPageLimit
		}
		if page.PageLimit < 1 || page.PageLimit > acquisition.MaxFeedPages || p > 0 && (resume != page.Resume || batch.limit != page.PageLimit || batch.source != page.Source) {
			return feedBatch{}, failure(503, "Invalid or inconsistent feed settings")
		}
		if start > 0 && (!page.Resume || page.PageLimit != cursor.Status.PageLimit || page.Source != cursor.Status.Source) {
			return feedBatch{}, failure(503, "Feed changed while resuming")
		}
		resume = page.Resume
		batch.pages, batch.limit = p+1, page.PageLimit
		before := len(received)
		batch.source = page.Source
		overlap := false
		for _, item := range page.Items {
			if item.Mirror != "" && !validBinding.MatchString(item.Mirror) || !validBinding.MatchString(item.Key) || item.Title == "" || len(item.Title) > 1200 || item.TMDBID < 0 {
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
		// Stop if an indexer ignores the offset and repeats its last page.
		if len(received) == before && (start+p > 0 || resume) {
			batch.gap = true
			break
		}
		if batch.pages == batch.limit {
			if resume && start+batch.pages < batch.limit*acquisition.MaxFeedWindows {
				batch.resumePage = start + batch.pages + 1
				batch.pending = batch.keys
				batch.keys = cursor.Seen
				return batch, nil
			}
			batch.gap = true
			break
		}
	}
	// Keep the newest window as the next checkpoint, including after
	// exhausting the bounded backfill or an indexer ignoring offsets.
	if maxKeys := batch.limit * acquisition.FeedPageSize; len(batch.keys) > maxKeys {
		batch.keys = slices.Clone(batch.keys[:maxKeys])
	}
	for _, key := range cursor.Seen {
		if len(batch.keys) >= batch.limit*acquisition.FeedPageSize {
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
	raw := indexerTitle(m)
	folded := medianame.TitleWords(raw)
	prefixes := feedTitlePrefixes(m, pack, folded)
	if original := medianame.Words(raw); original != folded {
		prefixes = append(prefixes, feedTitlePrefixes(m, pack, original)...)
	}
	return prefixes
}

func feedTitlePrefixes(m contract.Media, pack bool, title string) []string {
	if m.Kind == "movie" {
		return []string{title + " " + m.Year + " "}
	}
	if p := m.PackSpan; pack && p != nil {
		if len(p.Listed) > 0 {
			code := ":" + medianame.SeasonListLabel(p.Listed) + ":"
			return []string{"list:" + title + code, "list:" + title + " " + m.Year + code}
		}
		code := fmt.Sprintf(" s%02d s%02d ", p.First, p.Last)
		return []string{title + code, title + " " + m.Year + code}
	}
	if pack && m.AbsolutePackEnd > 0 {
		return []string{fmt.Sprintf("batch:%s:%d:%d:", title, packFirst(m), m.AbsolutePackEnd)}
	}
	if m.AbsoluteStart > 0 {
		return []string{fmt.Sprintf("absolute:%s:%d:", title, absoluteNumber(m))}
	}
	if m.Daily && !numberedDaily(m) {
		if m.ReleaseDate == "" {
			return nil
		}
		date := " " + medianame.Words(m.ReleaseDate) + " "
		bases := []string{title + date, title + " " + m.Year + date}
		if m.DailyTitle != "" {
			for i := range bases {
				bases[i] += m.DailyTitle + " "
			}
			return bases
		}
		if m.DailyPart == 0 || m.EpisodeEnd > 0 {
			return bases
		}
		// Avoid waking every monitor sharing the air date. Acquisition
		// still checks the entire original title before any submission.
		var prefixes []string
		for _, base := range bases {
			for _, label := range []string{"part ", "part", "pt ", "pt"} {
				prefixes = append(prefixes, fmt.Sprintf("%s%s%d ", base, label, m.DailyPart))
				if m.DailyPart < 10 {
					prefixes = append(prefixes, fmt.Sprintf("%s%s%02d ", base, label, m.DailyPart))
				}
			}
		}
		return prefixes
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

// Build outside the service lock. Look up each prefix in just the matching
// TMDB bucket and the bucket for notices without a provider ID.
type feedTitle struct{ title, mirror string }
type feedTitles map[int][]feedTitle

func indexFeed(items []acquisition.FeedNotice, kind string) feedTitles {
	normalize := medianame.Words
	if kind == "series" {
		normalize = medianame.EpisodeWords
	}
	out := feedTitles{}
	for _, item := range items {
		if kind == "series" {
			if title, list, _ := medianame.SeasonList(item.Title); len(list) > 0 {
				out[item.TMDBID] = append(out[item.TMDBID], feedTitle{"list:" + title + ":" + medianame.SeasonListLabel(list) + ":", item.Mirror})
				// A punctuation-normalized list would also wake a range.
				continue
			}
			if span, ok := medianame.SeasonPackLabel(item.Title); ok {
				// This is only a wakeup. The subsequent search verifies the
				// full season length and all remaining release labels.
				key := fmt.Sprintf("%s s%02d ", medianame.TitleWords(span.Prefix), span.Season)
				out[item.TMDBID] = append(out[item.TMDBID], feedTitle{key, item.Mirror})
			}
			if title, num, _, ok := medianame.Absolute(item.Title); ok {
				out[item.TMDBID] = append(out[item.TMDBID], feedTitle{fmt.Sprintf("absolute:%s:%d:", title, num), item.Mirror})
			} else if title, first, last, _, ok := medianame.AbsoluteBatch(item.Title); ok {
				out[item.TMDBID] = append(out[item.TMDBID], feedTitle{fmt.Sprintf("batch:%s:%d:%d:", title, first, last), item.Mirror})
			}
		}
		original := normalize(item.Title)
		out[item.TMDBID] = append(out[item.TMDBID], feedTitle{original, item.Mirror})
		if folded := normalize(medianame.TitleWords(item.Title)); folded != original {
			out[item.TMDBID] = append(out[item.TMDBID], feedTitle{folded, item.Mirror})
		}
	}
	for _, titles := range out {
		slices.SortFunc(titles, func(a, b feedTitle) int { return strings.Compare(a.title, b.title) })
	}
	return out
}

func (f feedTitles) matches(id int, prefix string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, titles := range [][]feedTitle{f[id], f[0]} {
			i, _ := slices.BinarySearchFunc(titles, prefix, func(a feedTitle, b string) int { return strings.Compare(a.title, b) })
			for ; i < len(titles) && strings.HasPrefix(titles[i].title, prefix); i++ {
				if !yield(titles[i].mirror) {
					return
				}
			}
		}
	}
}

func (f feedTitles) contains(id int, prefix string) bool {
	for range f.matches(id, prefix) {
		return true
	}
	return false
}

const maxFeedMirrors = 32

type feedMirror struct {
	Wake  time.Time `json:"wake,omitzero"`
	Wait  int       `json:"wait,omitempty"`
	Key   string    `json:"key"`
	Delay int       `json:"delay,omitempty"`
	At    time.Time `json:"at"`
}

func validMirrors(entries []feedMirror) bool {
	if len(entries) > maxFeedMirrors {
		return false
	}
	for _, e := range entries {
		if !e.Wake.IsZero() && (e.Wake.Before(e.At) || e.Wake.After(e.At.Add(24*time.Hour))) || !validBinding.MatchString(e.Key) || e.At.IsZero() || e.Delay < 0 || e.Delay > 10080 || e.Wait < 0 || e.Wait > 10080 {
			return false
		}
	}
	return true
}

// Cover one quiet feed poll plus jitter. A mirror cannot extend its own
// suppression window, affect another job or move a scheduled search later.
func (f feedTitles) wakes(j *fulfillmentJob, m contract.Media, order int, now time.Time) bool {
	return f.wakesAt(j, m, order, now, now)
}

func (f feedTitles) wakesAt(j *fulfillmentJob, m contract.Media, order int, now, at time.Time) bool {
	prefixes := feedPrefixes(m, j.PackGroup != "")
	if len(j.Rule.AdditionalSources) == 0 {
		return slices.ContainsFunc(prefixes, func(prefix string) bool { return f.contains(m.TMDBID, prefix) })
	}
	delay, wait := 0, 0
	if order > 0 {
		wait = j.Rule.AdditionalSources[order-1].WaitMinutes
		delay = j.Rule.AdditionalSources[order-1].DelayMinutes
	}
	return f.recordMatches(&j.FeedMirrors, m.TMDBID, prefixes, delay, wait, now, at)
}

func (f feedTitles) recordMatches(history *[]feedMirror, id int, prefixes []string, delay, wait int, now, at time.Time) bool {
	var recent []feedMirror
	seen := map[string]bool{}
	for _, e := range *history {
		if age := now.Sub(e.At); age >= 0 && age < 35*time.Minute {
			recent = append(recent, e)
			if e.Delay == delay && e.Wait == wait && !e.Wake.After(at) {
				seen[e.Key] = true
			}
		}
	}
	wake := false
	initial := len(recent)
	for _, prefix := range prefixes {
		for key := range f.matches(id, prefix) {
			if key == "" {
				wake = true
				continue
			}
			if !seen[key] {
				wake = true
				seen[key] = true
				recent = append(recent, feedMirror{Key: key, Delay: delay, Wait: wait, At: now, Wake: at})
				if len(recent)-initial == maxFeedMirrors {
					*history = slices.Clone(recent[initial:])
					return true
				}
			}
		}
	}
	if wake {
		*history = slices.Clone(recent[max(0, len(recent)-maxFeedMirrors):])
	}
	return wake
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
	return s.refreshFeedScope(ctx, now, scope, prior)
}

func (s *Service) refreshFeedScope(ctx context.Context, now time.Time, scope feedScope, prior feedCursor) error {
	batch, err := s.readFeed(ctx, scope, prior)
	policy := prior.Status.Policy
	routed := routeNotices(batch.items, policy, scope.kind, "feed")
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scope.key()
	active := s.state.activeFeeds(now)
	if _, ok := active[key]; !ok || policy.Paused || s.state.Feeds[key].Status.Revision != prior.Status.Revision || !s.state.Feeds[key].Next.Equal(prior.Next) {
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
	current := feedCursor{Status: contract.FeedStatus{Policy: policy, Revision: prior.Status.Revision, Source: prior.Status.Source, Kind: scope.kind, CheckedAt: now.Format(time.RFC3339)}}
	delay := 15 * time.Minute
	switch {
	case !batch.budgetReset.IsZero():
		current.Seen, current.Pending = prior.Seen, prior.Pending
		current.Status.Pages, current.Status.PageLimit, current.Status.ResumePage = prior.Status.Pages, prior.Status.PageLimit, prior.Status.ResumePage
		current.Quiet = prior.Quiet
		current.Status.Source = batch.source
		current.Status.Problem = "Hourly feed budget reached. Waiting for the next UTC hour."
		delay = max(time.Second, min(time.Hour, batch.budgetReset.Sub(now)))
	case err != nil:
		current.Status.Pages, current.Status.PageLimit = prior.Status.Pages, prior.Status.PageLimit
		current.Seen = prior.Seen
		current.Pending, current.Status.ResumePage = prior.Pending, prior.Status.ResumePage
		current.Failures = min(3, prior.Failures+1)
		delay = 15 * time.Minute << (current.Failures - 1)
		current.Status.Problem = "Feed unavailable. Scheduled title searches continue."
	default:
		current.Status.Pages, current.Status.PageLimit = batch.pages, batch.limit
		current.Seen = batch.keys
		current.Pending, current.Status.ResumePage = batch.pending, batch.resumePage
		delay, current.Quiet = feedInterval(prior.Quiet, len(batch.items), batch.gap || batch.resumePage > 0)
		current.Status.Source = batch.source
		current.Status.NewReleases = len(batch.items)
		current.Status.Filtered = routed.filtered
		if batch.gap {
			current.Status.Problem = "Feed window exceeded. Scheduled searches cover older titles."
		}
		var applyErr error
		current.Status.Searches, current.Status.Alerts, applyErr = next.applyNotices(scope, policy, routed, now)
		if applyErr != nil {
			return applyErr
		}
	}
	// IRC can deliver while the feed HTTP request is in flight.
	latest := s.state.Feeds[key]
	current.IRCSeen = latest.IRCSeen
	current.Status.IRCCheckedAt = latest.Status.IRCCheckedAt
	current.Status.IRCReleases, current.Status.IRCSearches, current.Status.IRCFiltered, current.Status.IRCAlerts = latest.Status.IRCReleases, latest.Status.IRCSearches, latest.Status.IRCFiltered, latest.Status.IRCAlerts
	current.Next = now.Add(delay + time.Duration(rand.IntN(60))*time.Second)
	current.Status.NextCheck = current.Next.Format(time.RFC3339)
	next.Feeds[key] = current
	return s.commit(next)
}

// One reader per discovery deployment, separate from the submission worker.
// A slow indexer cannot delay title searches or hold the service mutex.
func (s *Service) RunReleaseFeeds(ctx context.Context) {
	if s.path != "" {
		go s.runIRC(ctx)
	}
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
		if len(f.IRCSeen) > maxFeedKeys || slices.ContainsFunc(f.IRCSeen, func(k string) bool { return !validBinding.MatchString(k) }) || !validAnnouncements(f.Status.Policy) || f.Status.Revision < 0 || f.Status.Filtered < 0 || f.Status.Filtered > f.Status.NewReleases {
			return false
		}
		if f.Status.Pages < 0 || f.Status.Pages > f.Status.PageLimit || f.Status.PageLimit > acquisition.MaxFeedPages {
			return false
		}
		source, kind, ok := strings.Cut(key, "/")
		if !ok || !validBinding.MatchString(source) || !validKind(kind) || f.Status.Kind != kind || len(f.Seen) > maxFeedKeys || f.Quiet < 0 || f.Quiet > 3 || f.Failures < 0 || f.Failures > 3 || f.Next.IsZero() || f.Status.NextCheck != f.Next.UTC().Format(time.RFC3339) {
			return false
		}
		if _, err := time.Parse(time.RFC3339, f.Status.CheckedAt); err != nil {
			return false
		}
		if resume := f.Status.ResumePage; resume != 0 {
			limit := f.Status.PageLimit
			if limit == 0 || resume <= 1 || resume > limit*acquisition.MaxFeedWindows || (resume-1)%limit != 0 || len(f.Seen) == 0 || len(f.Pending) == 0 || len(f.Pending) > (resume-1)*acquisition.FeedPageSize {
				return false
			}
		} else if len(f.Pending) > 0 {
			return false
		}
		for _, id := range f.Pending {
			if !validBinding.MatchString(id) {
				return false
			}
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
