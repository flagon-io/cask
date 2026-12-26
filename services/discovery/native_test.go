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

func TestInterruptedNativeSubmissionWithoutReceipt(t *testing.T) {
	var lookups atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/movie/receipt" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("unexpected operation during recovery", r.URL.Path)
		}
		lookups.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "discovery.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("open", err)
		}
		return s
	}
	s := open()
	id := strings.Repeat("c", 32)
	s.state.Requests = []contract.Request{movieApproval(id)}
	client, _ := ident.NewV7()
	sel := acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("a", 64)}
	if _, err := s.queueMovie(id, sel, 0); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_, first, ok, err := s.claimFulfillment(now)
	if !ok || err != nil || !ident.ValidV7(first.DispatchID) {
		t.Fatal("claim", err)
	}
	for attempt := 1; attempt <= maxReconcileAttempts; attempt++ {
		s = open()
		r, j, ok, err := s.claimFulfillment(now)
		if !ok || err != nil || j.DispatchID != first.DispatchID || j.ReconcileAttempts != attempt || j.Display.Attempts != 1 {
			t.Fatal("recovery claim", err)
		}
		if err = s.dispatchMovie(t.Context(), r, j); err != nil {
			t.Fatal(err)
		}
		now = s.state.Jobs[id].NextAttempt
		if attempt < maxReconcileAttempts {
			if now.IsZero() {
				t.Fatal("no retry deadline")
			}
			if _, _, ok, err := s.claimFulfillment(now.Add(-time.Nanosecond)); ok || err != nil {
				t.Fatal("early retry")
			}
		}
	}
	s = open()
	j := s.state.Jobs[id]
	if j.Display.Status != "needs_review" || j.DispatchID != "" || j.Hash != "" || !j.NextAttempt.IsZero() || lookups.Load() != int32(maxReconcileAttempts) {
		t.Fatal("failed to stop", j.Display)
	}
	if ok, err := s.fulfillOne(t.Context()); ok || err != nil {
		t.Fatal("retried after review")
	}
}
