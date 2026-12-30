package catalog

import (
	"github.com/flagon-io/cask/services/catalog/contract"
	"slices"
	"testing"
)

func TestSonarrSubscriptionReview(t *testing.T) {
	show := contract.Item{ID: "s:4", SourceID: "s"}
	d := sonarrDetail{ID: 4, TVDBID: 3, Monitored: new(true), MonitorNewItems: "all", Seasons: []sonarrSeason{
		{new(2), new(false)}, {new(0), new(true)}, {new(1), new(true)},
	}}
	d.Statistics.TotalEpisodeCount = new(2)
	rows := []contract.EpisodeObservation{
		{Season: 0, Episode: 1, SonarrID: 1, Monitored: new(false)},
		{Season: 1, Episode: 2, SonarrID: 2, Monitored: new(true)},
		{Season: 1, Episode: 3, LibraryFile: new(true)},
	}
	plan := d.subscription(show, rows)
	if plan == nil || !slices.Equal(plan.Seasons, []int{0, 1}) || plan.Through != 2 || !plan.NewSeasons {
		t.Fatal(plan)
	}
	slices.Reverse(d.Seasons)
	if got := d.subscription(show, rows[:2]); got == nil || got.Snapshot != plan.Snapshot {
		t.Fatal("library-only episode or order changed the review")
	}
	for _, change := range []func(*sonarrDetail, []contract.EpisodeObservation){
		func(d *sonarrDetail, _ []contract.EpisodeObservation) { d.MonitorNewItems = "none" },
		func(d *sonarrDetail, _ []contract.EpisodeObservation) { d.Seasons[0].Monitored = new(false) },
		func(d *sonarrDetail, _ []contract.EpisodeObservation) { d.TVDBID++ },
		func(_ *sonarrDetail, r []contract.EpisodeObservation) { r[1].SonarrFile = true },
		func(_ *sonarrDetail, r []contract.EpisodeObservation) { r[0].Monitored = new(true) },
		func(_ *sonarrDetail, r []contract.EpisodeObservation) { r[0].SonarrID++ },
	} {
		copy := d
		copy.Seasons = slices.Clone(d.Seasons)
		eps := slices.Clone(rows)
		change(&copy, eps)
		if got := copy.subscription(show, eps); got == nil || got.Snapshot == plan.Snapshot {
			t.Fatal("stale review accepted")
		}
	}
	for _, change := range []func(*sonarrDetail){
		func(d *sonarrDetail) { d.MonitorNewItems = "" },
		func(d *sonarrDetail) { d.Seasons[0].Monitored = nil },
		func(d *sonarrDetail) { d.Seasons[0].SeasonNumber = d.Seasons[1].SeasonNumber },
		func(d *sonarrDetail) { d.Seasons = nil },
		func(d *sonarrDetail) { d.Statistics.TotalEpisodeCount = nil },
		func(d *sonarrDetail) { d.Monitored = new(false) },
	} {
		copy := d
		copy.Seasons = slices.Clone(d.Seasons)
		change(&copy)
		if copy.subscription(show, rows) != nil {
			t.Fatal("incomplete policy offered")
		}
	}
}
