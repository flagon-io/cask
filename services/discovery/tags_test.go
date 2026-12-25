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
