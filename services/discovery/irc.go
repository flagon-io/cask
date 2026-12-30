package discovery

import (
	"context"
	"log/slog"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/internal/irc"
)

func (s *Service) runIRC(ctx context.Context) {
	networks, err := irc.Load(filepath.Join(filepath.Dir(s.path), "irc.json"))
	if err != nil {
		slog.Warn("IRC disabled: check discovery/irc.json")
		return
	}
	if len(networks) == 0 {
		return
	}
	s.mu.Lock()
	s.ircChannels = map[string]string{}
	s.mu.Unlock()
	status := func(id, state string) {
		s.mu.Lock()
		s.ircChannels[id] = state
		s.mu.Unlock()
	}
	events := make(chan irc.Notice, 256)
	for _, network := range networks {
		go network.Run(ctx, events, status)
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	// Coalesce bursts into one bounded transaction per second. Backpressure
	// stays on the socket reader, not on the search or import workers.
	var pending []irc.Notice
	backoff := 5 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			for len(events) > 0 && len(pending) < 100 {
				pending = append(pending, <-events)
			}
			if len(pending) == 0 {
				continue
			}
			if err := s.applyIRC(pending, now.UTC()); err != nil {
				slog.Warn("Could not save IRC checkpoint, retrying")
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff + rand.N(backoff/2)):
				}
				backoff = min(time.Minute, 2*backoff)
				tick.Reset(time.Second)
				continue
			}
			backoff = 5 * time.Second
			pending = nil
		}
	}
}

func (s *Service) applyIRC(batch []irc.Notice, now time.Time) error {
	byChannel := map[string][]acquisition.FeedNotice{}
	for _, notice := range batch {
		words := medianame.Words(notice.Title)
		if words == "" {
			continue
		}
		key := announcementKey(notice.Channel, words, notice.TMDBID)
		byChannel[notice.Channel] = append(byChannel[notice.Channel], acquisition.FeedNotice{
			Title: notice.Title, TMDBID: notice.TMDBID, Key: key, Mirror: announcementKey("", words, 0),
		})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Feeds = maps.Clone(next.Feeds)
	changed := false
	for key, scope := range s.state.activeFeeds(now) {
		cursor := next.Feeds[key]
		p := cursor.Status.Policy
		notices := byChannel[p.IRCChannel]
		if p.Paused || p.IRCChannel == "" || len(notices) == 0 {
			continue
		}
		known := map[string]bool{}
		for _, k := range cursor.IRCSeen {
			known[k] = true
		}
		var fresh []acquisition.FeedNotice
		seen := slices.Clone(cursor.IRCSeen)
		for _, v := range notices {
			if known[v.Key] {
				continue
			}
			fresh = append(fresh, v)
			known[v.Key] = true
			seen = append(seen, v.Key)
		}
		if len(fresh) == 0 {
			continue
		}
		cursor.IRCSeen = seen[max(0, len(seen)-maxFeedKeys):]
		routed := routeNotices(fresh, p, scope.kind, "irc")
		searches, alerts, err := next.applyNotices(scope, p, routed, now)
		if err != nil {
			return err
		}
		cursor.Status.IRCCheckedAt = now.Format(time.RFC3339)
		cursor.Status.IRCReleases = len(fresh)
		cursor.Status.IRCFiltered = routed.filtered
		cursor.Status.IRCSearches = searches
		cursor.Status.IRCAlerts = alerts
		next.Feeds[key] = cursor
		changed = true
	}
	if changed {
		return s.commit(next)
	}
	return nil
}
