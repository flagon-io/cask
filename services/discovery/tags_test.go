package discovery

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestWantedTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	rows := []monitorRecord{
		{Media: contract.Media{Kind: "movie", Title: "Title", Year: "2026", TMDBID: 1}},
		{Media: contract.Media{Kind: "series", Title: "Series", Year: "2026", TMDBID: 2, SeasonNumber: 1, EpisodeNumber: 2}},
		{Media: contract.Media{Kind: "movie", Title: "Other", Year: "2026", TMDBID: 3}},
	}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *testMovieRule()}); err != nil {
		t.Fatal(err)
	}
	targets := []contract.MonitorTarget{}
	for _, m := range s.state.Monitors[:2] {
		targets = append(targets, contract.MonitorTarget{ID: m.ID, Revision: s.state.Jobs[m.ID].Display.Revision})
	}
	before := s.state.Jobs
	batch := contract.MonitorBatch{Action: "add_tag", Tag: "family", Targets: targets}
	apply := func(want int) {
		t.Helper()
		got, err := s.batchMonitors(t.Context(), batch)
		if want < 0 {
			if err == nil {
				t.Fatal("accepted invalid edit")
			}
		} else if err != nil || got.Count != want {
			t.Fatal(got, err)
		}
	}
	for _, bad := range []string{"", "a b", "-", "Bad", "family/night"} {
		batch.Tag = bad
		apply(-1)
	}
	batch.Tag = "family"
	apply(2)
	if !reflect.DeepEqual(before, s.state.Jobs) {
		t.Fatal("changed fulfillment jobs")
	}
	s = open()
	page := s.monitors(0, 1, monitorFilter{tag: "family"})
	if page.Total != 2 || len(page.Items) != 1 || page.Items[0].TagRevision != 1 || !slices.Equal(page.Tags, []string{"family"}) {
		t.Fatal(page)
	}
	if got := s.monitors(0, 1, monitorFilter{tag: "family", kind: "series", query: "s01e02"}); got.Total != 1 || got.Items[0].ID != targets[1].ID {
		t.Fatal(got)
	}
	if got := s.monitors(0, 10, monitorFilter{tag: "-"}); got.Total != 1 || got.Items[0].Media.Title != "Other" {
		t.Fatal(got)
	}
	if s.monitors(0, 1, monitorFilter{tag: "fam"}).Total != 0 {
		t.Fatal("partial tag matched")
	}
	targets[0].TagRevision = 1
	batch.Action = "remove_tag"
	apply(-1)
	if !s.state.Monitors[0].hasTag("family") {
		t.Fatal("stale review partially applied")
	}
	targets[1].TagRevision = 1
	batch.Action = "add_tag"
	apply(0)
	batch.Tag = "archive"
	apply(2)
	for i := range targets {
		targets[i].TagRevision++
	}
	batch.Action = "remove_tag"
	apply(2)
	s = open()
	if got := s.monitors(0, 10, monitorFilter{}); !slices.Equal(got.Tags, []string{"family"}) {
		t.Fatal(got.Tags)
	}
}

func TestProfileRoutes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rows := []monitorRecord{
		{Media: contract.Media{Kind: "series", Title: "Series", Year: "2025", ReleaseDate: "2099-02-01", TMDBID: 12, SeasonNumber: 1, EpisodeNumber: 1}},
		{Media: contract.Media{Kind: "movie", Title: "Future", Year: "2099", ReleaseDate: "2099-01-01", TMDBID: 100}},
	}
	if _, err := appendMonitors(&s.state, rows, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	cinema := contract.ReleaseProfile{Name: "Cinema", QualityLimits: rule.QualityLimits}
	cinema.Quality = "2160p"
	cinema.Fallback = "1080p"
	small := contract.ReleaseProfile{Name: "Small", QualityLimits: rule.QualityLimits}
	small.Codec = "av1"
	routes := []contract.TagRoute{{Tag: "movies", Profile: "Cinema"}, {Tag: "big", Profile: "Cinema"}, {Tag: "mobile", Profile: "Small"}}
	profiles := contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{cinema, small}, TagRoutes: &routes}}
	for _, bad := range []contract.TagRoute{{Tag: "movies", Profile: "Small"}, {Tag: "Bad", Profile: "Cinema"}, {Tag: "other", Profile: "Absent"}} {
		invalid := profiles
		list := append(slices.Clone(routes), bad)
		invalid.TagRoutes = &list
		if _, err := s.saveProfiles(invalid); err == nil {
			t.Fatal(bad)
		}
	}
	profiles, err := s.saveProfiles(profiles)
	if err != nil {
		t.Fatal(err)
	}
	targets := func() []contract.MonitorTarget {
		var out []contract.MonitorTarget
		for _, m := range s.state.Monitors {
			out = append(out, contract.MonitorTarget{ID: m.ID, Revision: s.state.Jobs[m.ID].Display.Revision, TagRevision: m.TagRevision})
		}
		return out
	}
	apply := func(b contract.MonitorBatch, want int) {
		t.Helper()
		res, err := s.batchMonitors(t.Context(), b)
		if want < 0 {
			if err == nil {
				t.Fatal("accepted invalid route", b)
			}
		} else if err != nil || res.Count != want {
			t.Fatal(res, err)
		}
	}
	apply(contract.MonitorBatch{Action: "pause", Targets: targets()[1:]}, 1)
	apply(contract.MonitorBatch{Action: "add_tag", Tag: "mobile", Targets: targets()[1:]}, 1)
	batch := contract.MonitorBatch{Action: "route_tags", Targets: targets(), RoutesRevision: profiles.Revision}
	apply(batch, -1)
	batch.Tag = "movies"
	apply(batch, -1)
	s = open()
	if len(s.state.Monitors[0].Tags) != 0 || !sameRule(s.state.Jobs[targets()[0].ID].Rule, rule) {
		t.Fatal("conflict partially changed first monitor")
	}
	batch.Targets = targets()[:1]
	apply(batch, 1)
	apply(batch, -1)
	batch.Tag = ""
	batch.Targets = targets()
	apply(contract.MonitorBatch{Action: "add_tag", Tag: "big", Targets: targets()[:1]}, 1)
	apply(batch, -1)
	batch.Targets = targets()
	batch.RoutesRevision++
	apply(batch, -1)
	batch.RoutesRevision--
	apply(batch, 1)
	s = open()
	batch.Targets = targets()
	apply(batch, 0)
	movie, episode := s.state.Jobs[batch.Targets[0].ID], s.state.Jobs[batch.Targets[1].ID]
	if movie.Rule.Quality != "2160p" || episode.Rule.Codec != "av1" || episode.Display.Status != "cancelled" || movie.Display.Message != "Scheduled for 2099-01-01" || movie.NextAttempt.IsZero() {
		t.Fatal(movie, episode)
	}
	for _, j := range []fulfillmentJob{movie, episode} {
		if !j.Rule.CopyToLibrary || j.Rule.SourceBinding != rule.SourceBinding || j.Rule.ClientBinding != rule.ClientBinding {
			t.Fatal("permissions changed")
		}
	}
	profiles.TagRoutes = nil
	profiles, err = s.saveProfiles(profiles)
	if err != nil || profiles.TagRoutes == nil || profiles.Revision != batch.RoutesRevision {
		t.Fatal("legacy write dropped routes", err)
	}
	profiles.TagRoutes = nil
	profiles.Items = profiles.Items[:1]
	profiles, err = s.saveProfiles(profiles)
	if err != nil || len(*profiles.TagRoutes) != 2 {
		t.Fatal("removed profile still mapped", err)
	}
	apply(batch, -1)
	profiles.TagRoutes = &[]contract.TagRoute{}
	if _, err := s.saveProfiles(profiles); err != nil || open().profiles().TagRoutes != nil {
		t.Fatal("failed to clear mappings", err)
	}
}
