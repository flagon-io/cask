package acquisition

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSourceHealthLifecycle(t *testing.T) {
	var reject atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("t") == "caps":
			fmt.Fprint(w, "<caps/>")
		case q.Get("q") == "":
			http.Error(w, "sensitive upstream body", 503)
		case reject.Load():
			http.Error(w, "sensitive upstream body", 403)
		default:
			fmt.Fprint(w, "<rss><channel></channel></rss>")
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	cfg := contract.AcquisitionConnectionConfig{Name: "Fixture", Kind: "torznab", URL: server.URL, Enabled: true, Secret: "secret-token"}
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err != nil {
		t.Fatal(err)
	}
	old, _ := s.connection(id)
	gen := s.generation
	ctx := t.Context()
	search := func() {
		t.Helper()
		if _, err := s.Search(ctx, "private title", id, 0, 10, 0); err != nil {
			t.Fatal(err)
		}
	}
	search()
	reject.Store(true)
	search()
	s.movieOptions(ctx, contract.MovieSearch{Title: "Sample", Year: "2026", Quality: "1080p"})
	if _, err := s.feedPage(ctx, contract.FeedQuery{Kind: "movie", SourceBinding: old.binding()}); err == nil {
		t.Fatal("unexpected feed success")
	}
	if probe, err := s.Probe(ctx, id); err != nil || !probe.Reachable {
		t.Fatal(probe, err)
	}
	check := func() {
		t.Helper()
		h := s.Connections().Items[0].Health
		if h == nil || h.Search == nil || h.Search.Failures != 2 || h.Search.LastSuccess == "" || h.Search.Failure != "credentials" || h.Feed == nil || h.Feed.Failure != "unavailable" || h.Probe == nil || h.Probe.LastSuccess == "" {
			t.Fatal("health mismatch", h)
		}
	}
	check()
	if gen != s.generation {
		t.Fatal("observations invalidated active selections")
	}
	raw, err := os.ReadFile(path + ".health")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{server.URL, "private title", "sensitive", "secret-token"} {
		if strings.Contains(string(raw), v) {
			t.Fatal("stored private data")
		}
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	check()
	reject.Store(false)
	search()
	canceled, stop := context.WithCancel(ctx)
	stop()
	s.observeSource(canceled, old, sourceSearch, context.Canceled)
	current, _ := s.connection(id)
	if current.Health == nil || current.Health.Search.Failures != 0 || current.Health.Search.LastFailure == "" || current.Health.Search.Failure != "" {
		t.Fatal("recovery not recorded")
	}
	cfg.Name = "Revised"
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	s.observeSource(ctx, old, sourceSearch, errors.New("late failure"))
	if s.Connections().Items[0].Health != nil {
		t.Fatal("superseded check leaked into new revision")
	}
	if err := os.WriteFile(path+".health", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if restored, err := Open(path); err != nil || len(restored.Connections().Items) != 1 {
		t.Fatal("invalid diagnostics blocked startup")
	}
}
