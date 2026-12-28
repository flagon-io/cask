package discovery

import (
	"context"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) holdEpisode(r contract.Request, j fulfillmentJob, m contract.Media, now time.Time, status, message string, delay time.Duration) (bool, error) {
	j.discardPreview()
	return s.holdMonitor(r, j, m, now, status, message, delay)
}

// Use the latest confirmed date in a combined range. If any episode is
// missing or undated the range has no confirmed release instant.
func (s *Service) verifyEpisodeSchedule(ctx context.Context, r contract.Request, j fulfillmentJob, now time.Time) (contract.Season, bool, error) {
	m := r.Media
	season, err := s.season(ctx, m.TMDBID, m.SeasonNumber)
	hold := func(status, message string, delay time.Duration) (contract.Season, bool, error) {
		wait, err := s.holdEpisode(r, j, m, now, status, message, delay)
		return contract.Season{}, wait, err
	}
	if err != nil {
		return hold("monitoring", "Cannot verify the air date. Retrying in one hour.", time.Hour)
	}
	if err := s.verifyAbsoluteOrder(ctx, m, season); err != nil {
		if e, ok := err.(serviceError); ok && (e.status == 409 || e.status == 404) {
			return hold("blocked", orderConflict().Error(), 0)
		}
		return hold("monitoring", "Cannot verify TMDB absolute order. Retrying in one hour.", time.Hour)
	}
	m.ReleaseDate = ""
	confirmed := 0
	for _, ep := range season.Episodes {
		if covers(m, ep.Number) && ep.AirDate != "" {
			m.ReleaseDate = max(m.ReleaseDate, ep.AirDate)
			confirmed++
		}
	}
	if confirmed != max(m.EpisodeNumber, m.EpisodeEnd)-m.EpisodeNumber+1 {
		m.ReleaseDate = ""
	}
	dailyOK := setDailyPart(season, &m)
	if !dailyOK && numberedDaily(r.Media) {
		m = r.Media
		return hold("blocked", "Cannot verify the numbered broadcast against its original TMDB episode. Review the episode before retrying.", 0)
	}
	if !dailyOK && r.Media.DailyMapping != nil {
		m = r.Media
		return hold("blocked", "The reviewed broadcast lineup changed. Review the part assignments before retrying.", 0)
	}
	if r.Media.DailyTitle != "" && (m.DailyTitle != r.Media.DailyTitle || m.DailyEpisodeID != r.Media.DailyEpisodeID) {
		m = r.Media
		return hold("blocked", "The same-day episode title or identity changed. Review the episode before retrying.", 0)
	}
	if !dailyOK {
		if m.EpisodeEnd > 0 {
			return hold("blocked", "The combined episodes no longer share one air date. Review the selection.", 0)
		}
		return hold("blocked", "Multiple episodes share a date without distinct titles or part numbers. Use numbered releases.", 0)
	}
	if m.TVMazeID > 0 {
		if err := s.refreshBroadcast(ctx, &m, season); err != nil {
			m = r.Media
			return hold("monitoring", "Waiting for a verified TVmaze broadcast time. Checking again in an hour.", broadcastDelay(now, now.Add(time.Hour*2)))
		}
		at := releaseInstant(m)
		if at.After(now) {
			return hold("monitoring", "TVmaze broadcast scheduled for "+m.BroadcastAt, broadcastDelay(now, at))
		}
		if m.BroadcastAt != r.Media.BroadcastAt || m.TVMazeEpisodeID != r.Media.TVMazeEpisodeID {
			return hold("monitoring", "TVmaze broadcast updated. Checking again before searching.", time.Second)
		}
	}
	at := releaseInstant(m)
	if at.IsZero() {
		return hold("monitoring", "Waiting for a confirmed air date", 24*time.Hour)
	}
	if at.After(now) {
		return hold("monitoring", "Scheduled for "+m.ReleaseDate, at.Sub(now))
	}
	if numberedDaily(m) && !numberedDaily(r.Media) {
		return hold("monitoring", "Shared broadcast date. Checking the numbered episode before searching.", time.Second)
	}
	if m.DailyTitle != r.Media.DailyTitle {
		return hold("monitoring", "Updated same-day episode title. Checking again before searching.", time.Second)
	}
	if m.DailyPart != r.Media.DailyPart {
		return hold("monitoring", "Updated episode part. Checking again before searching.", time.Second)
	}
	if m.ReleaseDate != r.Media.ReleaseDate {
		return hold("monitoring", "Updated episode air date. Checking again before searching.", time.Second)
	}
	return season, false, nil
}

// A new pack must cover only aired episodes, including unselected files.
// Existing confirmed transfers can still supply an already aired episode.
func (s *Service) checkPackSchedule(r contract.Request, j fulfillmentJob, season contract.Season, now time.Time) (bool, error) {
	aired := make(map[int]int, len(season.Episodes))
	today := now.UTC().Format(time.DateOnly)
	hold := func() (bool, error) {
		message := "Waiting for a complete, fully aired season. Checking again in six hours."
		if r.Media.AbsolutePackStart > 0 {
			message = "Waiting for every episode in the batch to air. Checking again in six hours."
		}
		return s.holdEpisode(r, j, r.Media, now, "monitoring", message, 6*time.Hour)
	}
	if r.Media.AbsoluteStart > 0 && !matchesAbsoluteSeason(r.Media, season) {
		return s.holdEpisode(r, j, r.Media, now, "blocked", "The season no longer matches the reviewed absolute range. Review the batch before downloading.", 0)
	}
	for _, ep := range season.Episodes {
		if !packIncludes(r.Media, ep.Number) {
			continue
		}
		if ep.AirDate == "" || ep.AirDate > today {
			return hold()
		}
		aired[ep.Number] = ep.ProviderID
	}
	s.mu.Lock()
	complete := true
	for _, m := range s.state.Monitors {
		if s.state.Jobs[m.ID].PackGroup != j.PackGroup {
			continue
		}
		id, ok := aired[m.Media.EpisodeNumber]
		if r.Media.AbsoluteGroup != "" && (m.Media.AbsoluteGroup != r.Media.AbsoluteGroup || id != m.Media.AbsoluteEpisodeID) {
			s.mu.Unlock()
			return s.holdEpisode(r, j, r.Media, now, "blocked", orderConflict().Error(), 0)
		}
		if !ok {
			complete = false
			break
		}
	}
	s.mu.Unlock()
	if !complete {
		return hold()
	}
	return false, nil
}
