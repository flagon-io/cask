package discovery

import (
	"encoding/json"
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

func TestReviewUnconfirmedTorrent(t *testing.T) {
	binding, hash := strings.Repeat("a", 64), strings.Repeat("b", 40)
	client, _ := ident.NewV7()
	var mode atomic.Value
	mode.Store("recover")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" || r.Method != "POST" {
			t.Error("unauthorized check")
		}
		step := mode.Load().(string)
		switch r.URL.Path {
		case "/v1/movie/receipt":
			var in acquisition.MovieDispatch
			if json.NewDecoder(r.Body).Decode(&in) != nil || !ident.ValidV7(in.DispatchID) {
				t.Error("missing dispatch")
			}
			out := acquisition.MovieResult{Status: "needs_review", ReviewHash: hash, DispatchID: in.DispatchID, ClientBinding: binding}
			switch step {
			case "client":
				out.ClientBinding = strings.Repeat("c", 64)
			case "reservation":
				out.ReviewHash = ""
			case "dispatch":
				out.DispatchID, _ = ident.NewV7()
			}
			_ = json.NewEncoder(w).Encode(out)
		case "/v1/movie/completion":
			var in acquisition.TransferLookup
			if json.NewDecoder(r.Body).Decode(&in) != nil || in.Hash != hash || in.ClientBinding != binding || in.ClientID != client || in.ClientRevision != 1 {
				t.Error("incorrect transfer lookup")
			}
			status := "waiting"
			if step == "missing" {
				status = "unavailable"
			}
			_ = json.NewEncoder(w).Encode(acquisition.TransferFile{Status: status})
		case "/v1/availability":
			if r.URL.Query().Get("fresh") != "true" {
				t.Error("stale inventory")
			}
			status := "no_match"
			if step == "managed" {
				status = "managed"
			}
			_, _ = w.Write([]byte(`{"items":[{"kind":"movie","tmdbId":123,"state":"` + status + `"}]}`))
		default:
			t.Error("unexpected write", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, DefaultTMDBURL)
		if err != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil {
			t.Fatal("open", err)
		}
		return s
	}
	s := open()
	id := strings.Repeat("a", 32)
	s.state.Requests = []contract.Request{movieApproval(id)}
	if _, err := s.queueMovie(id, acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: binding}, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := s.claimFulfillment(time.Now()); !ok || err != nil {
		t.Fatal("claim", err)
	}
	s = open()
	if ok, err := s.fulfillOne(t.Context()); !ok || err != nil {
		t.Fatal("recover", err)
	}
	s = open()
	job := s.state.Jobs[id]
	if !job.canFollowTorrent() || job.Hash != "" {
		t.Fatal("missing review", job.Display)
	}
	for _, step := range []string{"reservation", "dispatch", "client", "missing", "managed"} {
		mode.Store(step)
		if _, err := s.followTorrent(t.Context(), job.Display.ID, job.Display.Revision); err == nil || !s.state.Jobs[id].canFollowTorrent() {
			t.Fatal("unsafe review", step)
		}
	}
	mode.Store("verified")
	if _, err := s.followTorrent(t.Context(), job.Display.ID, job.Display.Revision); err != nil {
		t.Fatal(err)
	}
	if got := open().state.Jobs[id]; got.Hash != hash || got.Display.Status != "submitted" || got.ReviewDispatch != "" {
		t.Fatal("follow not persisted", got.Display)
	}
}

func TestTransferLinksOnlyForAdmin(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := ident.NewV7()
	r := movieApproval(strings.Repeat("a", 32))
	r.RequestedBy = "member"
	s.state.Requests = []contract.Request{r}
	job := fulfillmentJob{Display: contract.Fulfillment{Native: true, Status: "imported"}, Hash: strings.Repeat("b", 40), Selection: &acquisition.MovieSelection{ClientID: client}}
	s.state.Jobs = map[string]fulfillmentJob{r.ID: job}
	ref := func(admin bool) string {
		list := s.requestWindow(actor{"member", admin}, 0, 10, requestFilter{}, nil)
		if len(list.Items) != 1 || list.Items[0].Fulfillment == nil {
			t.Fatal("missing request")
		}
		return list.Items[0].Fulfillment.TransferID
	}
	if ref(true) != acquisition.ObservationID(client, job.Hash) || ref(false) != "" || s.state.Jobs[r.ID].Display.TransferID != "" {
		t.Fatal("incorrect access scope")
	}
	for _, change := range []func(*fulfillmentJob){
		func(j *fulfillmentJob) { j.Usenet = true },
		func(j *fulfillmentJob) { j.Hash = "" },
		func(j *fulfillmentJob) { j.Display.Native = false },
		func(j *fulfillmentJob) { j.Selection = nil },
	} {
		j := job
		change(&j)
		s.state.Jobs[r.ID] = j
		if ref(true) != "" {
			t.Fatal("unconfirmed job linked")
		}
	}
}
