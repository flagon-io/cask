package discovery

import (
	"context"
	"fmt"
	"github.com/flagon-io/cask/services/discovery/contract"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMultiSeasonPack(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	for _, pick := range []contract.PackSeason{{Season: 4, Episodes: []int{1}}, {Season: 3}, {Season: 3, Episodes: make([]int, 250)}} {
		bad := in
		bad.AdditionalSeasons = []contract.PackSeason{pick}
		if validExtraSeasons(bad) {
			t.Fatal("accepted invalid selection")
		}
	}
	m := contract.Media{Kind: "series", TMDBID: 42, Title: "A Show", SeasonNumber: 2}
	current := contract.Season{Number: 2, Episodes: []contract.Episode{{Number: 2, ProviderID: 22, AirDate: "2020-01-01"}, {Number: 1, ProviderID: 21, AirDate: "2020-01-01"}}}
	ctx := context.Background()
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
