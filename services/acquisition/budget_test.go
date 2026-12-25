package acquisition

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestQueryBudget(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, "<rss><channel></channel></rss>")
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Test", URL: srv.URL, Enabled: true, Kind: "torznab", HourlyQueries: 4, Secret: "fixture"}}
	if _, err = s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	old, _ := s.connection(id)
	gen := s.generation
	if _, err = s.feedPage(t.Context(), contract.FeedQuery{SourceBinding: old.binding(), Kind: "movie"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() { _, _ = s.Search(t.Context(), "example", id, 0, 10, 0) })
	}
	wg.Wait()
	if calls.Load() != 4 || s.generation != gen || s.Connections().Items[0].QueriesUsed != 4 {
		t.Fatal("budget not enforced", calls.Load())
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in.Name = "Renamed"
	in.Revision = 1
	if _, err = s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	current, _ := s.connection(id)
	if current.QueriesUsed != 4 || s.reserveQuery(current) == nil || s.reserveQuery(old) == nil {
		t.Fatal("lost usage after restart or edit")
	}
	if current.usageAt(time.Now().Add(time.Hour)).QueriesUsed != 0 {
		t.Fatal("window did not reset")
	}
	in.Revision = 2
	in.HourlyQueries = 0
	if _, err = s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	current, _ = s.connection(id)
	if err := s.reserveQuery(current); err != nil {
		t.Fatal(err)
	}
}
