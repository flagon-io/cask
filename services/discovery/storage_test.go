package discovery

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestMissingShareDefersSearch(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "state.json"), "http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	if s.checkStorage().Configured {
		t.Fatal("unexpected storage")
	}
	roots := config.Storage{ClientRoot: "/data/torrents", Downloads: filepath.Join(dir, "torrents"), Library: filepath.Join(dir, "media"), Shared: true}
	if err := s.ConfigureStorage(roots); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(roots.Library, 0700); err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	_, err = appendMonitors(&s.state, []monitorRecord{{Media: contract.Media{Kind: "movie", Title: "Test", Year: "2004", TMDBID: 123, ReleaseDate: "2004-04-10"}}}, monitorPolicy{Rule: *rule})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(time.Minute)
	if err := s.searchOne(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	j := s.state.Jobs[s.state.Monitors[0].ID]
	if !s.sharedOffline(j) || j.Searches != 0 || j.Display.Status != "monitoring" || !j.NextAttempt.Equal(now.Add(5*time.Minute)) {
		t.Fatal(j)
	}
	copyRule := *j.Rule
	copyRule.CopyToLibrary = false
	other := j
	other.Rule = &copyRule
	if s.sharedOffline(other) {
		t.Fatal("download only blocked")
	}
	if err := os.Mkdir(roots.Downloads, 0700); err != nil {
		t.Fatal(err)
	}
	if s.sharedOffline(j) {
		t.Fatal("restored share is offline")
	}
}
