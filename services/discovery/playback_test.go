package discovery

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestWatchMovieAccess(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	s.state.Requests = []contract.Request{
		{ID: "1", Status: "pending", RequestedBy: "viewer", Media: contract.Media{Kind: "movie"}},
		{ID: "2", Status: "approved", RequestedBy: "viewer", Media: contract.Media{Kind: "series"}},
	}
	for _, a := range []actor{{subject: "viewer"}, {subject: "admin", admin: true}} {
		p, err := s.followRequest(a, "1", nil, false)
		if err != nil || p.State != "pending" || p.Transfer != "" {
			t.Fatalf("%#v %v", p, err)
		}
		if _, err := s.followRequest(a, "2", nil, false); err == nil {
			t.Fatal("series treated as a single movie")
		}
	}
	if _, err := s.followRequest(actor{subject: "other"}, "1", nil, false); err == nil {
		t.Fatal("another viewer can see request")
	}
}

func TestPlaybackDeliverySurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	a := catalog.PlaybackLink{Transfer: strings.Repeat("a", 64), Video: strings.Repeat("b", 64)}
	b := catalog.PlaybackLink{Transfer: strings.Repeat("c", 64), Video: strings.Repeat("d", 64)}
	open := func() *Service {
		t.Helper()
		s, err := Open(path, DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	next := s.state
	next.PlaybackLinks = []catalog.PlaybackLink{a, b}
	if err := s.commit(next); err != nil {
		t.Fatal(err)
	}
	failed := httptest.NewServer(http.NotFoundHandler())
	defer failed.Close()
	if err := s.ConnectCatalog(failed.URL, "internal"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.flushPlaybackLink(t.Context()); err == nil || ok {
		t.Fatal("missing catalog acknowledged")
	}
	s = open()
	if len(s.state.PlaybackLinks) != 2 || s.state.PlaybackLinks[0] != b || s.state.PlaybackLinks[1] != a {
		t.Fatal("lost retry order")
	}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/availability/link-transfer" || r.Header.Get("Authorization") != "Bearer internal" {
			w.WriteHeader(403)
			return
		}
		io.Copy(w, r.Body)
	}))
	defer peer.Close()
	if err := s.ConnectCatalog(peer.URL, "internal"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ok, err := s.flushPlaybackLink(t.Context()); err != nil || !ok {
			t.Fatalf("delivery: %v %v", ok, err)
		}
	}
	if len(open().state.PlaybackLinks) != 0 {
		t.Fatal("delivery not persisted")
	}
}
