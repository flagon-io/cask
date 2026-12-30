package discovery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestMultiSeasonPack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tv/42/season/2" {
			fmt.Fprint(w, `{"season_number":2,"episodes":[{"season_number":2,"episode_number":1,"id":21,"air_date":"2020-01-01"},{"season_number":2,"episode_number":2,"id":22,"air_date":"2020-01-01"}]}`)
			return
		}
		if r.URL.Path == "/tv/42/season/4" {
			fmt.Fprint(w, `{"season_number":4,"episodes":[{"season_number":4,"episode_number":1,"id":41,"air_date":"2021-01-01"}]}`)
			return
		}
		if r.URL.Path != "/tv/42/season/3" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"season_number":3,"episodes":[{"season_number":3,"episode_number":1,"id":31,"air_date":"2020-01-01"}]}`)
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("fixture"); err != nil {
		t.Fatal(err)
	}
	in := contract.MonitorInput{Season: 2, Episodes: []int{1}, SeasonPack: true, Rule: *testMovieRule(), AdditionalSeasons: []contract.PackSeason{{Season: 3, Episodes: []int{1}}}}
	in.Rule.CopyToLibrary = true
	if !validExtraSeasons(in) {
		t.Fatal(in)
	}
	for _, pick := range []contract.PackSeason{{Season: 12, Episodes: []int{1}}, {Season: 2, Episodes: []int{1}}, {Season: 3}, {Season: 3, Episodes: make([]int, 250)}} {
		bad := in
		bad.AdditionalSeasons = []contract.PackSeason{pick}
		if validExtraSeasons(bad) {
			t.Fatal("accepted invalid selection")
		}
	}
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "A Show", SeasonNumber: 2}
	current := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 2, ProviderID: 22, AirDate: "2020-01-01"}, {Number: 1, ProviderID: 21, AirDate: "2020-01-01"}}}
	ctx := context.Background()
	sparse := in
	sparse.AdditionalSeasons = []contract.PackSeason{{Season: 4, Episodes: []int{1}}}
	picks, err := s.multiTargets(ctx, sparse, m, current)
	if !validExtraSeasons(sparse) || err != nil || len(picks) != 2 || picks[1].Media.SeasonNumber != 4 || !packContainsSeason(picks[0].Media, 3) || picks[0].Media.PackSpan.Last != 4 {
		t.Fatal(picks, err)
	}
	t.Run("title review pins skipped episodes", func(t *testing.T) {
		pick := sparse
		pick.MatchBoxTitles = true
		if validExtraSeasons(pick) {
			t.Fatal("enabled without inspection")
		}
		pick.InspectBoxSets = true
		season := current
		season.Episodes = slices.Clone(current.Episodes)
		season.Episodes[0].Name = "Tomorrow"
		season.Episodes[1].Name = "The Return"
		rows, err := s.multiTargets(ctx, pick, m, season)
		if err != nil {
			t.Fatal(err)
		}
		first := rows[0].Media
		if !validPackSpan(first) || !sameBatch(first, rows[1].Media) || first.PackSpan == rows[1].Media.PackSpan || first.PackSpan.TitleKey != medianame.BoxTitleKey(2, "The Return") {
			t.Fatal(first.PackSpan)
		}
		b, err := s.bundle(ctx, first, season, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		r := contract.Request{Media: first}
		q := searchWithRule(r, "1080p", &pick.Rule)
		q.SeasonPack = true
		if err := s.attachBoxTitles(ctx, &q, first, b.episodes); err != nil || len(q.BoxTitleKeys) != 4 || q.BoxTitleKeys[0] != first.PackSpan.TitleKey || q.BoxTitleKeys[1] != medianame.BoxTitleKey(2, "Tomorrow") {
			t.Fatal("stale or misordered title keys", err)
		}
		j := fulfillmentJob{PackGroup: "pack", Selection: &acquisition.MovieSelection{}}
		if importTransfer(r, j).BoxTitleKey != first.PackSpan.TitleKey {
			t.Fatal("lost import key")
		}
		const path = "Show/Season 02/The.Return.mkv"
		if j.videoConflict(r, path, path) != "" || j.videoConflict(r, path, "Show/Season 03/The.Return.mkv") == "" || j.videoConflict(r, path, "Show {tmdb-99}/Season 02/The.Return.mkv") == "" {
			t.Fatal("wrong episode or media identity")
		}
		j.PackGroup = ""
		if j.videoConflict(r, path, path) == "" {
			t.Fatal("matched unrelated transfer")
		}
		season.Episodes[0].Name = "Changed"
		if _, err := s.bundle(ctx, first, season, time.Now()); err == nil {
			t.Fatal("unselected title drift")
		}
		season.Episodes[0].Name = "The.Return"
		rows, err = s.multiTargets(ctx, pick, m, season)
		if err != nil || rows[0].Media.PackSpan.TitleKey != "" {
			t.Fatal("ambiguous title", err)
		}
	})
	t.Run("box episode inventory", func(t *testing.T) {
		pick := sparse
		pick.InspectBoxSets = true
		records, err := s.multiTargets(ctx, pick, m, current)
		if err != nil {
			t.Fatal(err)
		}
		row := records[0].Media
		q := searchWithRule(contract.Request{Media: row}, "1080p", &pick.Rule)
		if !slices.Equal(q.BoxEpisodeCounts, []int{2, 1, 1}) || !validPackSpan(row) || sameBatch(row, picks[0].Media) {
			t.Fatal("box coverage must include unselected episodes and intervening seasons")
		}
		row.PackSpan.BoxEpisodeCounts[1]++
		if _, err := s.bundle(ctx, row, current, time.Now()); err == nil {
			t.Fatal("changed episode counts")
		}
		pick.ListedPack = true
		records, err = s.multiTargets(ctx, pick, m, current)
		if err != nil || !slices.Equal(records[0].Media.PackSpan.BoxEpisodeCounts, []int{2, 1}) {
			t.Fatal("listed box", err)
		}
		pick.AdditionalSeasons = nil
		pick.ListedPack = false
		if validExtraSeasons(pick) {
			t.Fatal("single season box inspection")
		}
	})
	t.Run("exact list", func(t *testing.T) {
		list := sparse
		list.ListedPack = true
		selected, err := s.multiTargets(ctx, list, m, current)
		if err != nil || len(selected) != 2 || !validExtraSeasons(list) {
			t.Fatal(selected, err)
		}
		first, last := selected[0].Media, selected[1].Media
		middle := contract.Media{Kind: "series", TMDBID: m.TMDBID, SeasonNumber: 3}
		if !validPackSpan(last) || !sameBatch(first, last) || sameBatch(first, picks[0].Media) || overlapsSeasons(first, middle) || overlapsSeasons(middle, first) || !overlapsSeasons(last, picks[0].Media) {
			t.Fatal(first, last)
		}
		data, err := s.bundle(ctx, last, current, time.Now())
		if err != nil || len(data.episodes) != 3 {
			t.Fatal(data, err)
		}
		st := state{PackSkips: []packSkips{{Media: first}}}
		if st.packSkipIndex(last) != 0 || st.packSkipIndex(picks[0].Media) != -1 {
			t.Fatal("mixed range and list exclusions")
		}
		titles := indexFeed([]acquisition.FeedNotice{{TMDBID: 42, Title: "A.Show.Seasons.2.and.4.1080p"}}, "series")
		key := feedPrefixes(first, true)[0]
		compact := indexFeed([]acquisition.FeedNotice{{Title: "A.Show.S02+S04.1080p"}}, "series")
		if !compact.contains(42, key) || compact.contains(42, feedPrefixes(picks[0].Media, true)[0]) {
			t.Fatal("list woke range", compact)
		}
		if !titles.contains(42, key) || indexFeed([]acquisition.FeedNotice{{Title: "A.Show.S02-S04.1080p"}}, "series").contains(42, key) {
			t.Fatal(titles, key)
		}
		mixed := indexFeed([]acquisition.FeedNotice{{TMDBID: 42, Title: "A.Show.Seasons.4-5.and.2.1080p"}}, "series")
		extended := first
		extended.PackSpan = &contract.PackSpan{First: 2, Last: 5, Listed: []int{2, 4, 5}}
		if mixed.contains(42, key) || !mixed.contains(42, feedPrefixes(extended, true)[0]) {
			t.Fatal("mixed label woke incorrect monitors", mixed)
		}
		list.AdditionalSeasons = nil
		if validExtraSeasons(list) {
			t.Fatal("accepted single season list")
		}
	})
	t.Run("add from skipped season", func(t *testing.T) {
		other, err := Open("", srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if err = other.SetEnvironmentToken("fixture"); err != nil {
			t.Fatal(err)
		}
		other.roots.remote = "/downloads"
		if _, err = other.addMultiLocked(sparse, picks); err != nil {
			t.Fatal(err)
		}
		id := other.state.Monitors[1].ID
		job := other.state.Jobs[id]
		job.Hash, job.ClientBinding = "confirmed", job.Rule.ClientBinding
		job.Selection = &acquisition.MovieSelection{}
		updateJob(&job, "imported", "Imported")
		other.state.Jobs[id] = job
		for season, want := range map[int]int{0: 0, 2: 1, 3: 1, 4: 0} {
			out, err := other.packOptions(ctx, id, season)
			if err != nil || len(out.Episodes) != want || season != 0 && out.Season != season || season == 0 && out.Season != 4 {
				t.Fatal(season, out, err)
			}
		}
		input := contract.PackWrite{Revision: job.Display.Revision, PackSelection: contract.PackSelection{Season: 2, Episodes: []int{2}}}
		for _, bad := range []contract.PackSeason{{Season: 2, Episodes: []int{2}}, {Season: 3, Episodes: []int{1, 1}}, {Season: 4, Episodes: []int{1}}, {Season: 5, Episodes: []int{1}}, {Season: 3, Episodes: make([]int, 250)}} {
			input.AdditionalSeasons = []contract.PackSeason{bad}
			if _, err := other.extendPack(ctx, id, input); err == nil || len(other.state.Monitors) != 2 {
				t.Fatal("partial pack extension", bad.Season)
			}
		}
		input.AdditionalSeasons = []contract.PackSeason{{Season: 3, Episodes: []int{1}}}
		if added, err := other.extendPack(ctx, id, input); err != nil || added.Count != 2 {
			t.Fatal(added, err)
		}
		index := slices.IndexFunc(other.state.Monitors, func(row monitorRecord) bool { return row.Media.SeasonNumber == 3 })
		if index < 0 {
			t.Fatal("missing season three")
		}
		row := other.state.Monitors[index]
		attached := other.state.Jobs[row.ID]
		if row.Media.SeasonNumber != 3 || row.Media.EpisodeNumber != 1 || attached.Hash != job.Hash || attached.PackGroup != job.PackGroup || attached.Display.Status != "waiting" {
			t.Fatal(row, attached.Display)
		}
		if _, err := other.extendPack(ctx, id, input); err == nil || len(other.state.Monitors) != 4 {
			t.Fatal("duplicate episode")
		}
	})
	sparse.AdditionalSeasons = append(sparse.AdditionalSeasons, in.AdditionalSeasons...)
	if validExtraSeasons(sparse) {
		t.Fatal("unordered picks")
	}
	rows, err := s.multiTargets(ctx, in, m, current)
	if err != nil || len(rows) != 2 || !validPackSpan(rows[1].Media) || rows[1].Media.SeasonNumber != 3 {
		t.Fatal(rows, err)
	}
	m = rows[0].Media
	current.Episodes[0], current.Episodes[1] = current.Episodes[1], current.Episodes[0]
	if data, err := s.bundle(ctx, m, current, time.Now()); err != nil || len(data.episodes) != 3 {
		t.Fatal(data, err)
	}
	current.Episodes[1].AirDate = "2099-01-01"
	if _, err := s.bundle(ctx, m, current, time.Now()); err != errPackUnaired {
		t.Fatal(err)
	}
	current.Episodes[1].AirDate = "2020-01-01"
	current.Episodes[1].ProviderID = 23
	if _, err := s.bundle(ctx, m, current, time.Now()); err == nil {
		t.Fatal("ignored changed identity of unselected episode")
	}
	if out, err := s.addMultiLocked(in, rows); err != nil || out.Count != 2 {
		t.Fatal(out, err)
	}
	if out, err := s.addMultiLocked(in, rows); err != nil || out.Count != 0 {
		t.Fatal(out, err)
	}
	rows[1].Media.EpisodeNumber = 2
	if _, err := s.addMultiLocked(in, rows); err == nil {
		t.Fatal("overlapping pack accepted")
	}
}
