package catalog

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestVideoWatch(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(t.TempDir(), "catalog.json")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func() *Service {
		s, err := Open(cfg)
		must(err)
		return s.WithLibrary(root)
	}
	movies := filepath.Join(root, "movies")
	must(os.Mkdir(movies, 0700))
	s := open()
	run := func(w func() directoryWatch) func() {
		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() { defer close(stopped); s.runVideoChecks(ctx, 20*time.Millisecond, time.Hour, w) }()
		return func() {
			cancel()
			select {
			case <-stopped:
			case <-time.After(4 * time.Second):
				t.Fatal("watcher did not stop")
			}
		}
	}

	request := func(method, body string) (contract.VideoIndexPage, int) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/v1/video-index?view=changes", strings.NewReader(body))
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "admin")
		s.serveVideoIndex(w, r)
		var result contract.VideoIndexPage
		if w.Code == 200 && method == "GET" {
			must(json.Unmarshal(w.Body.Bytes(), &result))
		}
		return result, w.Code
	}
	wait := func(want func(contract.VideoIndexPage) bool) contract.VideoIndexPage {
		t.Helper()
		var result contract.VideoIndexPage
		var code int
		for until := time.Now().Add(6 * time.Second); time.Now().Before(until); time.Sleep(15 * time.Millisecond) {
			result, code = request("GET", "")
			if code == 200 && want(result) {
				return result
			}
		}
		t.Fatal("no matching scan", code, result)
		return result
	}
	schedule := func(body string) {
		t.Helper()
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); time.Sleep(15 * time.Millisecond) {
			_, status := request("PUT", body)
			if status == 200 {
				return
			}
			if status != 409 {
				t.Fatal("unexpected status", status)
			}
		}
		t.Fatal("could not save schedule")
	}
	stop := run(newDirectoryWatch)
	defer func() { stop() }()
	schedule(`{"revision":0,"interval":"watch"}`)
	wait(func(p contract.VideoIndexPage) bool { return p.WatchStatus == "active" && p.LastScan != "" })
	name := "TV/Show/Season 01/Show.S01E01.mkv"
	collectionFile(t, root, name)
	wait(func(p contract.VideoIndexPage) bool {
		return p.Present == 1 && p.Total == 1 && p.Entries[0].Change == "added"
	})
	episode := filepath.Join(root, name)
	must(os.WriteFile(episode, []byte("new video"), 0600))
	wait(func(p contract.VideoIndexPage) bool { return p.Total == 2 && p.Entries[0].Change == "changed" })
	away := filepath.Join(root, "outside")
	must(os.Rename(episode, away))
	wait(func(p contract.VideoIndexPage) bool { return p.Missing == 1 && p.Total == 3 })
	stop()
	must(os.Rename(away, episode))
	s = open()
	stop = run(newDirectoryWatch)
	wait(func(p contract.VideoIndexPage) bool {
		return p.WatchStatus == "active" && p.Missing == 0 && p.Total == 4 && p.Entries[0].Change == "returned"
	})
	collectionFile(t, root, "movies/new.mkv")
	last := wait(func(p contract.VideoIndexPage) bool { return p.Present == 2 && p.Total == 5 })
	must(os.Rename(movies, movies+".offline"))
	failed := wait(func(p contract.VideoIndexPage) bool { return p.Failed && p.WatchStatus == "fallback" })
	if failed.Missing != 0 || failed.LastScan != last.LastScan || failed.Present != 2 {
		t.Fatal("lost inventory on mount failure", failed)
	}
	stop()
	must(os.Rename(movies+".offline", movies))
	s = open()
	partial := &limitedWatch{}
	stop = run(func() directoryWatch { return partial })
	wait(func(p contract.VideoIndexPage) bool {
		return !p.Failed && p.Present == 2 && p.WatchStatus == "fallback"
	})
	stop()
	if partial.count != 2 || !partial.closed {
		t.Fatal("partial watch retained", partial)
	}
	s = open()
	stop = run(newDirectoryWatch)
	wait(func(p contract.VideoIndexPage) bool { return p.WatchStatus == "active" })
	schedule(`{"revision":1,"interval":"manual"}`)
	collectionFile(t, root, "movies/after.mkv")
	time.Sleep(120 * time.Millisecond)
	p := wait(func(p contract.VideoIndexPage) bool { return p.Settings.Interval == "manual" })
	if p.WatchStatus != "" || p.Present != 2 {
		t.Fatal("unexpected scan after disable", p)
	}
}

type limitedWatch struct {
	count  int
	closed bool
}

func (w *limitedWatch) add(*os.File) error {
	w.count++
	if w.count > 1 {
		return os.ErrPermission
	}
	return nil
}
func (*limitedWatch) changed() (bool, error) { return false, nil }
func (w *limitedWatch) close()               { w.closed = true }
