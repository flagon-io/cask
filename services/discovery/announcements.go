package discovery

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func announcementPhrases(raw string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}
	if !utf8.ValidString(raw) || utf8.RuneCountInString(raw) > 240 || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return nil, false
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 12 {
		return nil, false
	}
	for i, part := range parts {
		words := medianame.Words(part)
		if words == "" {
			return nil, false
		}
		parts[i] = " " + words + " "
	}
	return parts, true
}

func validAnnouncements(p contract.AnnouncementPolicy) bool {
	if len(p.Rules) > 8 || p.IRCChannel != "" && !validSourceID.MatchString(p.IRCChannel) {
		return false
	}
	for i, r := range p.Rules {
		if _, ok := announcementPhrases(r.IncludeAny); !ok || !slices.Contains([]string{"search", "notify", "both", "ignore"}, r.Action) || !slices.Contains([]string{"", "feed", "irc"}, r.Input) || r.IncludeAny == "" && r.Input == "" && i < len(p.Rules)-1 {
			return false
		}
	}
	include, ok := announcementPhrases(p.IncludeAny)
	exclude, valid := announcementPhrases(p.ExcludeAny)
	return ok && valid && p.DelayMinutes >= 0 && p.DelayMinutes <= 1440 && !slices.ContainsFunc(include, func(phrase string) bool { return slices.Contains(exclude, phrase) })
}

// Apply conditions to wakeups only. Keep every checkpoint ID, including
// rejected notices, so editing a filter cannot replay an old release.
func filterAnnouncements(items []acquisition.FeedNotice, p contract.AnnouncementPolicy) []acquisition.FeedNotice {
	if p.IncludeAny == "" && p.ExcludeAny == "" && !p.RequireTMDB {
		return items
	}
	include, _ := announcementPhrases(p.IncludeAny)
	exclude, _ := announcementPhrases(p.ExcludeAny)
	kept := make([]acquisition.FeedNotice, 0, len(items))
	for _, item := range items {
		if p.RequireTMDB && item.TMDBID == 0 {
			continue
		}
		title := " " + medianame.Words(item.Title) + " "
		matches := func(phrase string) bool { return strings.Contains(title, phrase) }
		if len(include) > 0 && !slices.ContainsFunc(include, matches) || slices.ContainsFunc(exclude, matches) {
			continue
		}
		kept = append(kept, item)
	}
	return kept
}

func (s *Service) saveAnnouncements(in contract.AnnouncementWrite) (contract.FeedStatus, error) {
	var none contract.FeedStatus
	if !validBinding.MatchString(in.SourceBinding) || !validKind(in.Kind) || in.Revision < 0 || !validAnnouncements(in.Policy) {
		return none, failure(400, "Use up to 12 nonempty phrases per list without conflicts and a delay of 0 to 1440 minutes.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	key := feedScope{in.SourceBinding, in.Kind}.key()
	cursor, ok := s.state.Feeds[key]
	if _, active := s.state.activeFeeds(now)[key]; !active || !ok {
		return none, failure(409, "Release feed is no longer active. Refresh Wanted.")
	}
	if len(in.Policy.Rules) == 0 {
		in.Policy.Rules = nil
	}
	if !reflect.DeepEqual(cursor.Status.Policy, in.Policy) {
		if in.Policy.IRCChannel != "" && in.Policy.IRCChannel != cursor.Status.Policy.IRCChannel {
			if _, enabled := s.ircChannels[in.Policy.IRCChannel]; !enabled {
				return none, failure(409, "This IRC channel is unavailable. Refresh Wanted.")
			}
		}

		if cursor.Status.Revision != in.Revision {
			return none, failure(412, "Subscription changed. Refresh Wanted and review it again.")
		}
		if cursor.Status.Policy.Paused && !in.Policy.Paused {
			cursor.Next = now
			cursor.Status.NextCheck = now.Format(time.RFC3339)
		}
		if cursor.Status.Policy.IRCChannel != in.Policy.IRCChannel {
			cursor.Status.IRCCheckedAt = ""
			cursor.Status.IRCReleases, cursor.Status.IRCSearches, cursor.Status.IRCFiltered, cursor.Status.IRCAlerts = 0, 0, 0, 0
		}
		cursor.Status.Policy = in.Policy
		cursor.Status.Revision++
		next := s.state
		next.Feeds = maps.Clone(next.Feeds)
		next.Feeds[key] = cursor
		if err := s.commit(next); err != nil {
			return none, err
		}
	}
	cursor.Status.SourceBinding = in.SourceBinding
	return cursor.Status, nil
}
