package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (st *state) setDelugeFollow(id string, f contract.DelugeFollow) {
	st.DelugeFollows = maps.Clone(st.DelugeFollows)
	if st.DelugeFollows == nil {
		st.DelugeFollows = map[string]contract.DelugeFollow{}
	}
	st.DelugeFollows[id] = f
}

func (s *Service) configureDelugeFollow(ctx context.Context, in contract.DelugeFollowWrite) (contract.DelugeFollow, error) {
	var none contract.DelugeFollow
	var client string
	if in.Action == "start" {
		if !validBinding.MatchString(in.Binding) {
			return none, failure(400, "Choose a Deluge queue.")
		}
		cfg := s.movieSettings(ctx)
		for _, q := range cfg.Endpoints.DelugeQueues {
			if q.Binding == in.Binding {
				client = q.Name
			}
		}
		if client == "" || !cfg.CanImport || !cfg.EndpointsAvailable {
			return none, failure(409, "Check the Deluge connection and download mapping.")
		}
	} else if in.Action != "stop" && in.Action != "check" || in.Binding != "" || in.MatchTitles || in.MatchLooseTitles || in.MatchDates {
		return none, failure(400, "Invalid watch action.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	old := next.DelugeFollows[in.RequestID]
	if old.Revision != in.Revision {
		return none, failure(412, "The watch changed. Refresh Requests.")
	}
	i := slices.IndexFunc(next.Requests, func(r contract.Request) bool { return r.ID == in.RequestID })
	if i < 0 {
		return none, failure(404, "Request not found.")
	}
	r := next.Requests[i]
	f := old
	now := time.Now().UTC()
	switch in.Action {
	case "stop":
		if old.Binding == "" {
			return none, failure(409, "This request has no active watch.")
		}
		f = none
	case "start":
		if old.Binding != "" || !next.acceptsDelugeRequest(r, now) && !next.seriesApproval(r) {
			return none, failure(409, "Choose an approved, released movie or approved series without another download job or delegation.")
		}
		if (in.MatchTitles || in.MatchLooseTitles || in.MatchDates) && (r.Media.Kind != "series" || r.Season != nil && *r.Season == 0) {
			return none, failure(400, "Only regular seasons can use episode titles or air dates.")
		}
		f = contract.DelugeFollow{MatchLooseTitles: in.MatchLooseTitles, MatchDates: in.MatchDates, MatchTitles: in.MatchTitles, Binding: in.Binding, Client: client, NextCheck: now.Format(time.RFC3339Nano)}
	case "check":
		if old.Binding == "" || r.Status != "approved" {
			return none, failure(409, "This request has no active watch.")
		}
		f.NextCheck = now.Format(time.RFC3339Nano)
		f.Message = ""
	}
	f.Revision = old.Revision + 1
	next.setDelugeFollow(r.ID, f)
	return f, s.commit(next)
}

// One reader for all watches. Select the oldest deadline first, including
// across restarts. A slow queue never holds the ordinary search worker.
func (s *Service) RunDelugeFollows(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.checkDelugeFollow(ctx, time.Now().UTC()); err != nil {
				slog.Warn("could not save Deluge watch result")
			}
		}
	}
}

func (s *Service) checkDelugeFollow(ctx context.Context, now time.Time) error {
	scope := s.delugeSnapshot()
	if len(scope.DelugeFollows) == 0 {
		return nil
	}
	var req contract.Request
	var f contract.DelugeFollow
	var oldest time.Time
	for _, r := range scope.Requests {
		watch := scope.DelugeFollows[r.ID]
		if watch.Binding == "" || r.Status != "approved" {
			continue
		}
		if _, assigned := scope.Jobs[r.ID]; assigned {
			continue
		}
		due, err := time.Parse(time.RFC3339Nano, watch.NextCheck)
		if err == nil && !due.After(now) && (req.ID == "" || due.Before(oldest)) {
			req, f, oldest = r, watch, due
		}
	}
	if req.ID == "" {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	started := time.Now()
	message, more := s.followCompleted(bounded, scope, req, f)
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if next.DelugeFollows[req.ID] != f {
		return nil
	}
	if _, assigned := next.Jobs[req.ID]; assigned {
		return nil
	}
	f.LastCheck = now.Format(time.RFC3339Nano)
	delay := 15*time.Minute + time.Duration(rand.IntN(60))*time.Second
	if more {
		// Let other due watches run first. Rebuild the queue and all
		// ownership checks on the next pass, including after a restart.
		delay = time.Since(started) + time.Duration(15+rand.IntN(10))*time.Second
		message += " Checking for more episodes shortly."
	}
	f.NextCheck = now.Add(delay).Format(time.RFC3339Nano)
	f.Message = message
	next.setDelugeFollow(req.ID, f)
	return s.commit(next)
}

// A follow is scoped to one approval and the original connection revision.
// Never infer uniqueness from an incomplete or truncated queue.
func (s *Service) followMatches(ctx context.Context, scope delugeScope, r contract.Request, f contract.DelugeFollow) ([]delugeMatch, bool) {
	title := medianame.Words(r.Media.Title)
	if title == "" || !validBinding.MatchString(f.Binding) {
		return nil, false
	}
	scope.byBinding = map[string][]delugeCandidate{f.Binding: {{request: r, newJob: true, title: title + " "}}}
	scope.automatic = true
	scope.matchTitles = f.MatchTitles
	scope.matchDates = f.MatchDates
	scope.matchLooseTitles = f.MatchLooseTitles
	scope.looseEpisodes = map[int]map[string]looseEpisode{}
	// Share provider reads across torrents in one pass. Confirmation
	// starts a new pass and fetches the season data again.
	scope.watchSeasons = delugeSeasons{}
	scope.watchLineups = map[int][]int{}
	scan := acquisition.DelugeScan{Watch: true, Titles: map[string][]string{f.Binding: {title}}}
	var matches []delugeMatch
	var queueKey string
	for ctx.Err() == nil {
		rows, err := s.delugePage(ctx, scan)
		if err != nil || rows.Observed != 1 || rows.Truncated || rows.Unavailable != 0 || rows.Skipped != 0 {
			return nil, false
		}
		if !validBinding.MatchString(rows.QueueKey) || queueKey != "" && queueKey != rows.QueueKey {
			return nil, false
		}
		queueKey = rows.QueueKey
		for _, row := range rows.Sources {
			if row.Snapshot.Lookup.ClientBinding != f.Binding {
				return nil, false
			}
			candidates, err := s.matchDelugeFiles(ctx, scope, row.ExistingTransfer, row.Snapshot)
			if err != nil {
				return nil, false
			}
			if len(candidates) > maxRequests-len(matches) {
				return nil, false
			}
			matches = append(matches, candidates...)
		}
		if rows.Next == "" {
			return matches, true
		}
		if !validBinding.MatchString(rows.Next) || rows.Next <= scan.After || len(rows.Sources) == 0 || rows.Next != rows.Sources[len(rows.Sources)-1].TransferID {
			return nil, false
		}
		scan.After = rows.Next
	}
	return nil, false
}

func uniqueDelugeFiles(matches []delugeMatch) []delugeMatch {
	counts := map[string]int{}
	for _, m := range matches {
		counts[m.option.ID]++
		for _, id := range m.option.AdditionalEpisodes {
			counts[id]++
		}
	}
	var out []delugeMatch
	for _, m := range matches {
		if counts[m.option.ID] == 1 && !slices.ContainsFunc(m.option.AdditionalEpisodes, func(id string) bool { return counts[id] != 1 }) {
			out = append(out, m)
		}
	}
	return out
}

func (s *Service) followCompleted(ctx context.Context, scope delugeScope, r contract.Request, f contract.DelugeFollow) (string, bool) {
	if !scope.acceptsDelugeRequest(r, time.Now().UTC()) && !scope.seriesApproval(r) {
		return "Check the approval, release date, blocklist and ownership before importing.", false
	}
	matches, ok := s.followMatches(ctx, scope, r, f)
	if !ok {
		return "Incomplete scan. Check the queue, files and mapping or review matches manually.", false
	}
	if len(matches) == 0 {
		return "Waiting for a completed video matching this request.", false
	}
	unique := uniqueDelugeFiles(matches)
	var pending []delugeMatch
	more := false
	for i, m := range unique {
		if slices.ContainsFunc(m.job.delugeSources(), scope.sourceAssigned) || s.monitorAvailability(ctx, m.media, m.job) != "no_match" {
			continue
		}
		pending = append(pending, m)
		if len(pending) == 12 {
			more = i+1 < len(unique)
			break
		}
	}
	if len(pending) == 0 {
		return "Multiple copies or an ownership conflict. Review matches in Find in Deluge.", false
	}
	// Repeat discovery, including the episode schedule and the file receipts.
	// A new alternative or changed source must not win by queue order.
	fresh, ok := s.followMatches(ctx, scope, r, f)
	changed := "Matches changed during verification. Checking again later."
	if !ok {
		return changed, false
	}
	verified := map[string]bool{}
	for _, m := range uniqueDelugeFiles(fresh) {
		verified[m.option.Key] = true
	}
	var choices []contract.DelugeImportChoice
	for i, m := range pending {
		if !verified[m.option.Key] {
			return changed, false
		}
		pending[i].followRevision = f.Revision
		choices = append(choices, contract.DelugeImportChoice{DelugeTarget: m.option.DelugeTarget, Key: m.option.Key})
	}
	if _, err := s.commitDeluge(ctx, pending, choices); err != nil {
		return "Import held. Check ownership, storage and the selected queue.", false
	}
	message := "Queued one video. The original stays in Deluge."
	if len(pending[0].job.MovieSources) > 0 {
		message = fmt.Sprintf("Queued all %d movie parts. Originals stay in Deluge.", len(pending[0].job.MovieSources))
	}
	if len(pending) > 1 {
		message = fmt.Sprintf("Queued %d videos. Originals stay in Deluge.", len(pending))
	}
	if len(matches) > len(unique) {
		message += " Review multiple copies in Find in Deluge."
	}
	return message, more
}
