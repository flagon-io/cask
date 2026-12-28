package discovery

import (
	"github.com/flagon-io/cask/services/discovery/contract"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Public examples only. Never use the installed catalog or create a transfer.
func TestLiveReleaseEligibility(t *testing.T) {
	if os.Getenv("CASK_LIVE_RELEASES") != "1" {
		t.Skip("explicit opt-in required")
	}
	s, err := Open("", DefaultTMDBURL)
	if err != nil || s.SetEnvironmentToken(os.Getenv("CASK_TMDB_READ_TOKEN")) != nil {
		t.Fatal("configure TMDB")
	}
	ctx := t.Context()
	for _, sample := range []struct {
		id                int
		region, kind, day string
	}{
		{693134, "US", "digital", "2024-04-16"}, {693134, "GB", "digital", "2024-04-15"},
		{872585, "DE", "theatrical", "2023-07-20"}, {872585, "US", "theatrical", "2023-07-21"},
		{346698, "GB", "physical", "2023-10-23"}, {346698, "US", "physical", "2023-10-17"},
		{693134, "DE", "premiere", ""},
	} {
		t.Run("movie/"+strconv.Itoa(sample.id)+"/"+sample.region, func(t *testing.T) {
			window := contract.MovieWindow{Region: sample.region, Type: sample.kind}
			m, err := s.provider.monitorDetail(ctx, s.token(), "movie", sample.id, &window)
			if err != nil || m.ReleaseDate != sample.day || m.MovieWindow == nil || *m.MovieWindow != window {
				t.Fatalf("review %s date %q (%v)", sample.kind, m.ReleaseDate, err)
			}
			if sample.day == "" {
				if released(m, time.Now()) {
					t.Fatal("unconfirmed release became eligible")
				}
				return
			}
			at, err := time.Parse(time.DateOnly, sample.day)
			if err != nil || released(m, at.Add(-time.Second)) || !released(m, at) {
				t.Fatal("wrong release boundary")
			}
			var job fulfillmentJob
			schedule(&job, m, at.Add(-time.Minute))
			if !job.NextAttempt.Equal(at) {
				t.Fatal("wrong search deadline")
			}
		})
	}
	for _, sample := range []struct {
		id     int
		counts []int
	}{
		{46260, []int{52, 52, 54, 62}},
		{37854, []int{61, 16, 14, 39, 13, 52, 33, 35, 73, 45, 26, 14, 101, 58, 62, 50, 56, 55, 74, 14, 197, 67, 25}},
		{85937, []int{26, 7, 11, 11, 8}},
	} {
		t.Run("series/"+strconv.Itoa(sample.id), func(t *testing.T) {
			opts, err := s.seriesSearchOptions(ctx, sample.id, "")
			if err != nil || len(opts.AbsoluteGroups) == 0 {
				t.Fatal("missing groups", err)
			}
			for _, group := range opts.AbsoluteGroups {
				chosen, err := s.seriesSearchOptions(ctx, sample.id, group.GroupID)
				if err != nil || chosen.AbsoluteOrder == nil {
					t.Fatal("order unavailable", err)
				}
				for i, count := range sample.counts {
					n := i + 1

					season, err := s.season(ctx, sample.id, n)
					if err != nil || len(season.Episodes) != count {
						t.Fatalf("review season %d (%v)", n, err)
					}
					rows := chosen.AbsoluteOrder.Seasons
					idx := slices.IndexFunc(rows, func(r contract.SeasonNumbering) bool { return r.Season == n })
					var row contract.SeasonNumbering
					var irregular []int
					if idx >= 0 {
						row = rows[idx]
					} else {
						for _, alt := range chosen.AbsoluteOrder.Irregular {
							if alt.Season == n {
								irregular = alt.Positions
								row.FirstEpisode = alt.FirstEpisode
							}
						}
						if len(irregular) != count {
							t.Fatalf("missing season %d", n)
						}
						row.First = irregular[0]
					}
					first := max(row.FirstEpisode, 1)
					m := contract.Media{TMDBID: sample.id, Kind: "series", SeasonNumber: n, AbsoluteGroup: group.GroupID, AbsoluteStart: row.First - first + 1}
					if len(irregular) > 0 {
						m.AbsoluteStart = row.First
					}
					positions, err := s.verifiedPositions(ctx, m, season)
					if err != nil || len(positions) != count || len(irregular) == 0 && !consecutive(positions) || len(irregular) > 0 && !slices.Equal(irregular, positions) {
						t.Fatalf("season %d failed verification (%v)", n, err)
					}
					for _, ep := range season.Episodes {
						m.EpisodeNumber = ep.Number
						m.AbsoluteEpisodeID = ep.ProviderID
						if len(irregular) > 0 && ep.Number >= first && ep.Number-first < len(irregular) {
							m.AbsolutePosition = irregular[ep.Number-first]
						}
						if ep.Number < first || ep.Number >= first+count || !validAbsolute(m) || searchWithRule(contract.Request{Media: m}, "1080p", testMovieRule()).Absolute != positions[ep.Number-first] {
							t.Fatalf("season %d episode %d mapped incorrectly", n, ep.Number)
						}
					}
					t.Logf("season %d verified %d episode IDs and positions from E%d", n, count, first)
					time.Sleep(300 * time.Millisecond)
				}
			}
		})
	}
}
