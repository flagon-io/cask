package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestMissingPackEpisode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	src, lib := t.TempDir(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path, DefaultTMDBURL)
	must(err)
	s.roots.library = lib
	rule := testMovieRule()
	rule.CopyToLibrary = true
	var rows []monitorRecord
	for n := 1; n <= 2; n++ {
		rows = append(rows, monitorRecord{Media: contract.Media{Kind: "series", TMDBID: 12, Title: "Show", Year: "2025", ReleaseDate: "2025-03-01", SeasonNumber: 1, EpisodeNumber: n, AbsoluteStart: 13, AbsolutePackEnd: 14}})
	}
	_, err = appendTargets(&s.state, rows, monitorPolicy{Rule: *rule}, true)
	must(err)
	first, other := s.state.Monitors[0], s.state.Monitors[1]
	a, b := first.ID, other.ID
	original, err := ident.NewV7()
	must(err)
	s.state.retainSkips(monitorRecord{ID: original, Media: first.Media}, fulfillmentJob{Excluded: []string{strings.Repeat("b", 64)}})
	client, err := ident.NewV7()
	must(err)
	var active, download processing.Receipt
	must(os.WriteFile(filepath.Join(src, "episode.mkv"), []byte("test"), 0600))
	must(processing.Import(t.Context(), src, lib, processing.Movie{Title: "Show", Year: "2025", TMDBID: 12, Season: 1, Episode: first.Media.EpisodeNumber, Path: "episode.mkv", Size: 4, Source: &download, Receipt: &active}))
	j, peer := s.state.Jobs[a], s.state.Jobs[b]
	group, err := ident.NewV7()
	must(err)
	j.PackGroup, peer.PackGroup = group, group
	putJob(&s.state, b, peer)
	j.Selection = &acquisition.MovieSelection{ReleaseID: strings.Repeat("e", 64), ClientID: client, ClientRevision: 1, Quality: "1080p"}
	j.PackOwner = a
	j.Hash, j.ClientBinding, j.ImportMode = "confirmed", rule.ClientBinding, "copy"
	j.ReleaseKey = strings.Repeat("f", 64)
	j.AutoReplace, j.PackRetries = true, 1
	j.Published = &publication{Library: active, Download: download}
	updateJob(&j, "imported", "Imported")
	putJob(&s.state, a, j)
	must(os.Remove(filepath.Join(lib, active.Path)))
	report, err := s.checkFiles(t.Context())
	must(err)
	if report.Missing != 1 {
		t.Fatal(report)
	}
	j = s.state.Jobs[a]
	action := contract.MonitorWrite{Revision: j.Display.Revision, MonitorAction: contract.MonitorAction{Action: "reacquire_episode"}}
	reject := func() {
		t.Helper()
		if _, err := s.changeMonitor(a, action); err == nil || s.state.Jobs[a].PackGroup == "" || len(s.state.RetiredSkips) != 1 {
			t.Fatal("detached without confirmed peers")
		}
	}
	reject()
	usePack(&peer, j)
	wrong := peer
	selection := *peer.Selection
	selection.ClientRevision++
	wrong.Selection = &selection
	putJob(&s.state, b, wrong)
	reject()
	putJob(&s.state, b, peer)
	display := s.monitors(0, 10, monitorFilter{status: "missing"})
	if display.Total != 1 || !display.Items[0].CanReacquireEpisode || display.Items[0].CanReacquire || !display.Items[0].CanRestore {
		t.Fatal(display)
	}
	action.Action = "reacquire"
	reject()
	action.Action = "reacquire_episode"
	_, err = s.changeMonitor(a, action)
	must(err)
	s, err = Open(path, DefaultTMDBURL)
	must(err)
	if _, err = s.changeMonitor(a, action); err == nil {
		t.Fatal("replayed approval")
	}
	got := s.state.Jobs[a]
	if got.ReacquireFolder == 0 || got.PackGroup != "" || got.PackOwner != "" || got.AutoReplace || got.PackRetries != 0 || got.Hash != "" || got.Display.Status != "monitoring" || got.ReleaseScope != original || len(got.Excluded) != 1 || len(s.state.RetiredSkips) != 0 || got.Published.Library != active {
		t.Fatal("incorrect episode state", got.Display)
	}
	if m := s.state.Monitors[0].Media; m.AbsoluteStart != 13 || m.AbsolutePackEnd != 0 || m.EpisodeNumber != first.Media.EpisodeNumber {
		t.Fatal(m)
	}
	if kept := s.state.Jobs[b]; kept.PackGroup != peer.PackGroup || kept.Hash != peer.Hash || kept.PackOwner != a || kept.Display != peer.Display || *kept.Selection != *peer.Selection || !download.Matches(src) {
		t.Fatal("changed shared transfer")
	}
}
