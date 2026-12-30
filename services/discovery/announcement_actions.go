package discovery

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications/contract"
)

func announcementKey(channel, title string, tmdb int) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", channel, title, tmdb))))
}

type routedNotices struct {
	searches, alerts feedTitles
	filtered         int
}

func routeNotices(items []acquisition.FeedNotice, p contract.AnnouncementPolicy, kind, input string) routedNotices {
	var searches, alerts []acquisition.FeedNotice
	filtered := len(items)
	for _, notice := range filterAnnouncements(items, p) {
		action := "search"
		if len(p.Rules) > 0 {
			action = "ignore"
			title := " " + medianame.Words(notice.Title) + " "
			for _, rule := range p.Rules {
				if rule.Input != "" && rule.Input != input {
					continue
				}
				phrases, _ := announcementPhrases(rule.IncludeAny)
				if len(phrases) == 0 || slices.ContainsFunc(phrases, func(v string) bool { return strings.Contains(title, v) }) {
					action = rule.Action
					break
				}
			}
		}
		if action == "ignore" {
			continue
		}
		filtered--
		if action == "search" || action == "both" {
			searches = append(searches, notice)
		}
		if action == "notify" || action == "both" {
			// Alert suppression spans indexer and IRC copies of the same title.
			notice.Mirror = announcementKey("", medianame.Words(notice.Title), 0)
			alerts = append(alerts, notice)
		}
	}
	return routedNotices{indexFeed(searches, kind), indexFeed(alerts, kind), filtered}
}

// Advance only existing searches. Announcements never supply a download
// URL or replace a monitor's ownership, client, quality or release checks.
// The caller commits the checkpoint, wakeups and alerts together.
func (next *state) applyNotices(scope feedScope, p contract.AnnouncementPolicy, routed routedNotices, now time.Time) (searches, alerts int, err error) {
	if p.Paused || len(routed.searches)+len(routed.alerts) == 0 {
		return
	}
	wakeAt := now.Add(time.Duration(p.DelayMinutes) * time.Minute)
	next.Jobs = maps.Clone(next.Jobs)
	for r := range next.work() {
		j := next.Jobs[r.ID]
		if !feedCandidate(r, j, now) || r.Media.Kind != scope.kind || j.SearchFailures > 0 {
			continue
		}
		order := j.Rule.SourceOrder(scope.source)
		if order < 0 {
			continue
		}
		if len(routed.alerts) > 0 {
			// Match alerts independently of search deadlines and source delays.
			if routed.alerts.recordMatches(&j.FeedAlerts, r.Media.TMDBID, feedPrefixes(r.Media, j.PackGroup != ""), 0, 0, now, now) {
				if len(next.Outbox) >= maxOutbox {
					return 0, 0, failure(503, "Notification backlog is full")
				}
				id, e := ident.NewV7()
				if e != nil {
					return 0, 0, e
				}
				title := shorten(r.Media.Title, 180)
				if r.Media.Kind == "series" {
					title += fmt.Sprintf(" S%02dE%02d", r.Media.SeasonNumber, r.Media.EpisodeNumber)
				}
				subject := j.Display.ID
				event := notifications.Event{ID: id, Type: "release.matched", Subject: subject, Time: now.UTC(), Data: notifications.MediaEvent{
					ID: subject, Title: title, TMDBID: r.Media.TMDBID, Kind: r.Media.Kind, Version: 1, Status: "matched",
				}}
				if alerts == 0 {
					next.Outbox = slices.Clone(next.Outbox)
				}
				next.Outbox = append(next.Outbox, event)
				alerts++
			}
		}
		if len(routed.searches) > 0 && j.NextAttempt.After(wakeAt) && routed.searches.wakesAt(&j, r.Media, order, now, wakeAt) {
			j.NextAttempt = wakeAt
			message := "New release detected. Checking matches."
			if p.DelayMinutes > 0 {
				message = "New release detected. Checking matches at " + wakeAt.Format(time.RFC3339)
			}
			updateJob(&j, "monitoring", message)
			searches++
		}
		next.Jobs[r.ID] = j
	}
	return
}
