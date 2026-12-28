package discovery

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// A rescheduled episode may have been searched before its postponement.
// A cooldown, submitted download or paused job keeps its own deadline.
func (m monitorRecord) awaitingAirDate(j fulfillmentJob, now time.Time) bool {
	if m.Media.TVMazeID != 0 || m.Media.Kind != "series" || m.Media.EpisodeEnd != 0 || j.Display.Status != "monitoring" ||
		j.Selection != nil || j.PackTrial != "" || j.PackGroup != "" || j.Hash != "" {
		return false
	}
	if m.Media.ReleaseDate == "" {
		return j.NextAttempt.IsZero()
	}
	date := releaseInstant(m.Media)
	return date.After(now) && j.NextAttempt.Equal(date)
}

// Reuse one season result across existing monitors, including those created
// before a subscription. Never infer cancellation from an omitted episode.
func (st *state) applyEpisodeCalendar(series int, season contract.Season, now time.Time, reviewed map[string]int) {
	episodes := make(map[int]contract.Episode, len(season.Episodes))
	for _, ep := range season.Episodes {
		episodes[ep.Number] = ep
	}
	copied, jobsCopied := false, false

	for i, m := range st.Monitors {
		if m.Media.TMDBID != series || m.Media.SeasonNumber != season.Number {
			continue
		}
		j := st.Jobs[m.ID]
		if reviewed != nil && reviewed[m.ID] != j.Display.Revision || !m.awaitingAirDate(j, now) {
			continue
		}
		ep, ok := episodes[m.Media.EpisodeNumber]
		if !ok && reviewed == nil {
			continue
		}
		if !copied {
			st.Monitors = slices.Clone(st.Monitors)
			copied = true
		}
		m.CalendarCheck = now.UTC().Add(24 * time.Hour)
		if !ok {
			m.CalendarCheck = now.UTC().Add(time.Hour)
		}
		updated := m.Media
		updated.ReleaseDate = ep.AirDate
		if !setDailyPart(season, &updated) && (m.Media.DailyMapping != nil || numberedDaily(m.Media)) {
			st.Monitors[i] = m
			continue
		}
		if m.Media.DailyTitle != "" && (updated.DailyTitle != m.Media.DailyTitle || updated.DailyEpisodeID != m.Media.DailyEpisodeID) {
			// Do not silently replace a pinned identity on a calendar refresh.
			st.Monitors[i] = m
			continue
		}
		identityChanged := m.Media.DailyTitle != updated.DailyTitle || m.Media.DailyEpisodeID != updated.DailyEpisodeID
		if ok && (identityChanged || m.Media.DailyPart != updated.DailyPart || m.Media.ReleaseDate != ep.AirDate || ep.Name != "" && ep.Name != m.EpisodeName) {
			if !jobsCopied {
				st.Jobs = maps.Clone(st.Jobs)
				jobsCopied = true
			}
			if ep.Name != "" {
				m.EpisodeName = ep.Name
			}
			if identityChanged || m.Media.ReleaseDate != ep.AirDate || m.Media.DailyPart != updated.DailyPart {
				m.Media = updated
				schedule(&j, m.Media, now)
			} else {
				j.Display.Revision++
				j.Display.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
			}
			st.Jobs[m.ID] = j
		}
		st.Monitors[i] = m
	}
}

// On idle subscription ticks refresh at most one distant season. Near-term
// dates and unknown dates already have a first-search check within a day.
func (s *Service) refreshDistantEpisodes(ctx context.Context, now time.Time) error {
	s.mu.Lock()

	var title, season int
	var earliest time.Time
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if m.CalendarCheck.After(now) || !j.NextAttempt.After(now.Add(24*time.Hour)) || !m.awaitingAirDate(j, now) {
			continue
		}
		if title == 0 || m.CalendarCheck.Before(earliest) {
			title, season, earliest = m.Media.TMDBID, m.Media.SeasonNumber, m.CalendarCheck
		}
	}
	if title == 0 {
		s.mu.Unlock()
		return nil
	}
	reviewed := map[string]int{}
	for _, m := range s.state.Monitors {
		if m.Media.TMDBID == title && m.Media.SeasonNumber == season && m.awaitingAirDate(s.state.Jobs[m.ID], now) {
			reviewed[m.ID] = s.state.Jobs[m.ID].Display.Revision
		}
	}
	s.mu.Unlock()
	fresh, err := s.season(ctx, title, season)
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		fresh = contract.Season{Number: season}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.applyEpisodeCalendar(title, fresh, now, reviewed)
	return s.commit(next)
}
