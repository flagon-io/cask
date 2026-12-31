package catalog

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestContinueWatching(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s.progressDB != nil {
			s.progressDB.Close()
		}
	})
	data := snapshot{files: map[string]*localVideo{}}
	add := func(title string, ids ...string) {
		data.items = append(data.items, contract.Item{SourceID: localID, ID: localID + ":" + title})
		for i, id := range ids {
			track := contract.PlaybackTrack{ID: id, Bytes: int64(i + 1)}
			if len(ids) > 1 {
				track.Season = 1
				track.Episode = i + 1
			}
			data.files[id] = &localVideo{titleID: title, track: track}
		}
	}
	save := func(id string, done bool) {
		t.Helper()
		_, err := s.savePosition("alice", id, contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 5, Duration: 10, Completed: done}})
		if err != nil {
			t.Fatal(err)
		}
	}
	shelf := func(viewer string) []contract.ContinueItem {
		t.Helper()
		entries, history, err := s.continueWatching(t.Context(), data, viewer)
		if err != nil {
			t.Fatal(err)
		}
		if viewer != "alice" && len(history) != 0 {
			t.Fatal("personal history leaked across viewers")
		}
		return entries
	}
	add("film", "movie")
	add("finished", "watched")
	add("gap", "a", "b", "c")
	add("rerun", "one", "two")
	add("show", "first", "second", "third", "larger")
	data.files["larger"].track.Episode = 3
	delete(data.files, "b")
	save("removed", false)
	save("watched", true)
	save("a", true)
	save("two", true)
	save("one", true)
	save("first", false)
	save("movie", false)
	save("second", true)
	entries := shelf("alice")
	if len(entries) != 2 || entries[0].Track.ID != "larger" || entries[0].Track.Progress != nil || entries[1].Track.ID != "movie" || entries[1].Track.Progress.Seconds != 5 {
		t.Fatalf("unexpected recommendations: %+v", entries)
	}
	if len(shelf("bob")) != 0 || len(shelf("")) != 0 || data.files["movie"].track.Progress != nil {
		t.Fatal("progress escaped the viewer scope")
	}
	_, history, err := s.continueWatching(t.Context(), data, "alice")
	if err != nil || len(history) != 5 || history[0].Track.ID != "second" || !history[0].Track.Progress.Completed || history[4].Track.ID != "watched" {
		t.Fatalf("expected completed titles and latest episodes without removed files, got %+v, %v", history, err)
	}
	add("combined", "double", "duplicate", "after")
	data.files["double"].track.EpisodeEnd = 2
	save("double", true)
	if got := shelf("alice"); len(got) != 3 || got[0].Track.ID != "after" {
		t.Fatalf("did not advance past combined video: %v", got)
	}
	add("rewatch", "previous", "paused")
	save("paused", false)
	save("previous", true)
	got := shelf("alice")
	if len(got) != 4 || got[0].Track.ID != "paused" || got[0].Track.Progress == nil || got[0].Track.Progress.Seconds != 5 {
		t.Fatalf("lost next episode position after a rewatch: %v", got)
	}
	if data.files["paused"].track.Progress != nil || len(shelf("bob")) != 0 {
		t.Fatal("next episode position escaped the viewer scope")
	}
	for i := range 15 {
		id := fmt.Sprintf("more%d", i)
		add(id, id)
		save(id, false)
	}
	if got := shelf("alice"); len(got) != 12 || got[0].Track.ID != "more14" || got[11].Track.ID != "more3" {
		t.Fatal("expected twelve most recent titles")
	}
}

func TestHistoryFailurePreservesInventory(t *testing.T) {
	s := &Service{cache: snapshot{at: time.Now(), items: []contract.Item{{ID: "film"}}, files: map[string]*localVideo{"film": {}}}}
	page, err := s.pageFor(t.Context(), contract.Filter{Limit: 10}, "alice")
	if err != nil || !page.HistoryUnavailable || len(page.Items) != 1 || len(page.ContinueWatching) != 0 {
		t.Fatalf("inventory unavailable: %+v %v", page, err)
	}
}
