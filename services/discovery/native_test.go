package discovery

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestNativeGuardAndCrash(t *testing.T) {
	var submits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/availability" || r.URL.Query().Get("fresh") != "true" {
			submits.Add(1)
			return
		}
		_, _ = w.Write([]byte(`{"items":[{"kind":"movie","tmdbId":1,"state":"managed"}]}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
		t.Fatal("connect")
	}
	id := strings.Repeat("b", 32)
	s.state.Requests = []contract.Request{{ID: id, Status: "pending", Media: contract.Media{Title: "Movie", Kind: "movie", Year: "2026", TMDBID: 1}}}
	client, _ := ident.NewV7()
	sel := acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("a", 64)}
	if _, err = s.queueMovie(id, sel, 0); err == nil {
		t.Fatal("pending request")
	}
	s.state.Requests[0].Status = "approved"
	a, err := s.queueMovie(id, sel, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.queueMovie(id, sel, 0)
	if err != nil || a.Fulfillment.ID != b.Fulfillment.ID {
		t.Fatal("duplicate job")
	}
	if _, err = s.queueFulfillment(id, 1); err == nil {
		t.Fatal("manager conflict")
	}
	if ok, err := s.fulfillOne(t.Context()); !ok || err != nil || s.state.Jobs[id].Display.Status != "blocked" || submits.Load() != 0 {
		t.Fatal("conflict check")
	}
	if _, err := s.queueMovie(id, sel, s.state.Jobs[id].Display.Revision); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.claimFulfillment(time.Now()); !ok || err != nil {
		t.Fatal("claim")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.fulfillOne(t.Context()); ok || err != nil || s.state.Jobs[id].Display.Status != "needs_review" {
		t.Fatal("interrupted submission must never replay")
	}
	if _, err := s.queueMovie(id, sel, s.state.Jobs[id].Display.Revision); err == nil {
		t.Fatal("replayed uncertain submission")
	}
}
