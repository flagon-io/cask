package discovery

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func TestLiveBroadcast(t *testing.T) {
	if os.Getenv("CASK_LIVE_BROADCAST") != "1" {
		t.Skip("explicit opt-in required")
	}
	s, err := Open("", DefaultTMDBURL)
	if err != nil || s.ConfigureTVMaze(DefaultTVMazeURL) != nil || s.SetEnvironmentToken(os.Getenv("CASK_TMDB_READ_TOKEN")) != nil {
		t.Fatal("configure TMDB and TVmaze")
	}
	for _, sample := range [][3]int{{1396, 1, 7}, {1399, 1, 10}, {66732, 1, 8}, {57243, 5, 13}, {100088, 1, 9}} {
		t.Run(strconv.Itoa(sample[0]), func(t *testing.T) {
			ctx := t.Context()
			m, err := s.provider.detail(ctx, s.token(), "series", sample[0])
			if err != nil {
				t.Fatal("TMDB series", err)
			}
			season, err := s.season(ctx, m.TMDBID, sample[1])
			if err != nil {
				t.Fatal("TMDB season", err)
			}
			show, err := s.mazeSchedule(ctx, m)
			if err != nil {
				t.Fatal("TVmaze", err)
			}
			m.TVMazeID = show.ID
			m.AllowDateOnly = true
			m.SeasonNumber = season.Number
			checked, dateOnly := 0, 0
			for _, row := range season.Episodes {
				ep := m
				ep.EpisodeNumber = row.Number
				ep.ReleaseDate = row.AirDate
				show.assign(&ep, row.Name, season)
				at := releaseInstant(ep)
				if at.IsZero() || !validBroadcast(ep) || released(ep, at.Add(-time.Second)) || !released(ep, at) {
					t.Errorf("episode %d has no valid schedule", row.Number)
					continue
				}
				if ep.BroadcastAt == "" {
					dateOnly++
				}
				// Pace public API reads, including the two show lookups per season.
				time.Sleep(1300 * time.Millisecond)
				if err := s.refreshBroadcast(ctx, &ep, season); err != nil || !releaseInstant(ep).Equal(at) {
					t.Errorf("episode %d schedule refresh failed: %v", row.Number, err)
					continue
				}
				checked++
			}
			if checked != sample[2] {
				t.Errorf("expected %d episodes, got %d", sample[2], checked)
			}
			t.Logf("matched and refreshed %d/%d (%d date only)", checked, len(season.Episodes), dateOnly)
		})
		time.Sleep(3 * time.Second)
	}
}
