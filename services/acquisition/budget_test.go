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
	if current.QueriesUsed != 4 || s.reserveQuery(current, manualQuery) == nil || s.reserveQuery(old, manualQuery) == nil {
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
	if err := s.reserveQuery(current, manualQuery); err != nil {
		t.Fatal(err)
	}
}

func TestInteractiveReserve(t *testing.T) {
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
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Shared", URL: srv.URL, Enabled: true, Kind: "torznab", HourlyQueries: 6, InteractiveReserve: 7, Secret: "fixture"}}
	if _, err = s.Put(id, in); err == nil {
		t.Fatal("reserve larger than budget")
	}
	in.InteractiveReserve = 3
	if _, err = s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	c, _ := s.connection(id)
	ctx := t.Context()
	// Manual usage before the backlog starts comes out of the reserve first.
	if _, err = s.Search(ctx, "film", id, 0, 10, 0); err != nil {
		t.Fatal(err)
	}
	q := contract.MovieSearch{Title: "Film", Year: "2025", Quality: "1080p", RequestID: "automatic", Rule: &contract.MovieRule{SourceBinding: c.binding()}}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { s.movieOptions(ctx, q) })
		wg.Go(func() { _, _ = s.feedPage(ctx, contract.FeedQuery{Kind: "movie", SourceBinding: c.binding()}) })
	}
	wg.Wait()
	if calls.Load() != 4 {
		t.Fatal("backlog spent reserve", calls.Load())
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in.Revision = 1
	in.Name = "Renamed"
	if _, err = s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	c, _ = s.connection(id)
	q.Rule.SourceBinding = c.binding()
	if opts, _, _ := s.movieOptions(ctx, q); opts.QueryRetryAt == "" || opts.Unavailable != 1 || calls.Load() != 4 {
		t.Fatal("edit or restart reset cap", opts)
	}
	q.RequestID = "preview"
	s.movieOptions(ctx, q)
	q.Rule = nil
	q.RequestID = "manual"
	s.movieOptions(ctx, q)
	_, _ = s.Search(ctx, "film", id, 0, 10, 0)
	c, _ = s.connection(id)
	if calls.Load() != 6 || c.InteractiveUsed != 3 || c.QueriesUsed != 6 {
		t.Fatal("incorrect total", calls.Load(), c.InteractiveUsed, c.QueriesUsed)
	}
	if next := c.usageAt(time.Now().Add(time.Hour)); next.InteractiveUsed != 0 || next.QueriesUsed != 0 {
		t.Fatal("usage carried over")
	}
}

func TestRateLimitedRecheckNeverCallsClient(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/indexer" {
			t.Error("contacted client before fresh release check")
		}
		if n := calls.Add(1); n <= 2 {
			fmt.Fprintf(w, `<rss><channel><response offset="0" total="%d"/><item><title>Film.2025.1080p.WEB</title><link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link><size>1500000000</size><attr name="seeders" value="5"/></item></channel></rss>`, n)
			return
		}
		w.Header().Set("Retry-After", "900")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	s, _ := Open("")
	clientID, _ := ident.NewV7()
	sourceID, _ := ident.NewV7()
	for id, c := range map[string]contract.AcquisitionConnectionConfig{
		clientID: {Name: "Client", Kind: "deluge", URL: srv.URL, Enabled: true, Secret: "fixture"},
		sourceID: {Name: "Source", Kind: "torznab", URL: srv.URL + "/indexer", Enabled: true, Secret: "fixture", HourlyQueries: 10, InteractiveReserve: 2},
	} {
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	source, _ := s.connection(sourceID)
	client, _ := s.connection(clientID)
	q := contract.MovieSearch{Title: "Film", Year: "2025", Quality: "1080p", TMDBID: 1, RequestID: "job", Rule: &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8}, SourceBinding: source.binding(), ClientBinding: client.binding()}}
	preview, _, _ := s.movieOptions(t.Context(), q)
	if len(preview.Items) != 1 {
		t.Fatal(preview)
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{ReleaseID: preview.Items[0].ID, Quality: q.Quality, ClientID: clientID, ClientRevision: 1}}
	for range 2 {
		res := s.dispatch(t.Context(), in)
		until, err := time.Parse(time.RFC3339Nano, res.QueryRetryAt)
		if res.Status != "deferred" || err != nil || time.Until(until) < 14*time.Minute {
			t.Fatal(res, err)
		}
	}
	_, _ = s.Search(t.Context(), "Film", sourceID, 0, 10, 0)
	if calls.Load() != 3 {
		t.Fatal("bypassed cooldown", calls.Load())
	}
	in.Selection.ClientRevision++
	if s.dispatch(t.Context(), in).Status != "blocked" {
		t.Fatal("stale destination was deferred")
	}
}

func TestIndexerPriority(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<rss><channel><item><title>Example</title><guid>fixture</guid></item></channel></rss>`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range []int{0, 50, 2, 51, -1} {
		id, _ := ident.NewV7()
		_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Priority: n, Name: fmt.Sprint(i), URL: fmt.Sprintf("%s/%d", server.URL, i), Kind: "torznab", Enabled: true, Secret: "fixture"}})
		if (err != nil) != (n > 50 || n < 0) {
			t.Fatal(n, err)
		}
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := s.Search(t.Context(), "Example", "", 0, 25, 0)
	if err != nil || len(out.Items) != 3 || out.Items[0].Priority != 2 || out.Items[1].Priority != 25 || out.Items[2].Priority != 50 || s.movieEndpoints().Sources[0].Name != "2" {
		t.Fatal(err, out)
	}
}
