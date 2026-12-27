package acquisition

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestNZBRestartAndDuplicateSuppression(t *testing.T) {
	var adds atomic.Int32
	var outage atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path == "/newznab/api" && q.Get("apikey") == "indexer-key" {
			if q.Get("t") == "get" && q.Get("id") == "movie" {
				fmt.Fprint(w, `<nzb><file><segments><segment>fixture@example.test</segment></segments></file></nzb>`)
			} else {
				fmt.Fprint(w, `<rss><channel><item><title>Example.Movie.2024.1080p.WEB</title><enclosure url="/newznab/api?t=get&amp;id=movie"/><size>1600000000</size><attr name="tmdbid" value="1002"/></item></channel></rss>`)
			}
			return
		}
		if r.URL.Path != "/sabnzbd/api" || q.Get("apikey") != "client-key" {
			t.Error("unexpected endpoint or credentials")
			w.WriteHeader(400)
			return
		}
		switch mode := q.Get("mode"); mode {
		case "queue", "history":
			if outage.Load() {
				w.WriteHeader(503)
				return
			}
			if q.Get("search") != "Example.Movie.2024.1080p.WEB" && q.Get("nzo_ids") != "SABnzbd_nzo_test" {
				t.Error("unscoped lookup")
			}
			slots := "[]"
			if mode == "history" && adds.Load() > 0 {
				slots = `[{"nzo_id":"SABnzbd_nzo_test","status":"Completed","storage":"/done/job"}]`
			}
			fmt.Fprintf(w, `{"%s":{"slots":%s}}`, mode, slots)
		case "addfile":
			if r.Method != "POST" || q.Get("nzbname") != "Example.Movie.2024.1080p.WEB" {
				t.Error("unexpected submission")
			}
			adds.Add(1)
			fmt.Fprint(w, `{"status":true,"nzo_ids":["SABnzbd_nzo_test"]}`)
		default:
			t.Error("unrecognized client action")
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "acquisition.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	client, _ := ident.NewV7()
	source, _ := ident.NewV7()
	for id, c := range map[string]contract.AcquisitionConnectionConfig{
		client: {Kind: "sabnzbd", Name: "Client", URL: srv.URL + "/sabnzbd", Secret: "client-key", Enabled: true, AllowSubmissions: true},
		source: {Kind: "newznab", Name: "Source", URL: srv.URL + "/newznab/api", Secret: "indexer-key", Enabled: true},
	} {
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := s.movieEndpoints()
	if len(endpoints.Clients) != 1 || len(endpoints.Sources) != 1 {
		t.Fatal("expected one NZB source and client")
	}
	rule := &contract.MovieRule{ClientBinding: endpoints.Clients[0].Binding, SourceBinding: endpoints.Sources[0].Binding, CopyToLibrary: true, QualityLimits: contract.QualityLimits{Quality: "1080p", Fallback: "720p", MinMiB: 10, MaxGiB: 10, MinSeeders: 1}}
	q := contract.MovieSearch{Title: "Example Movie", Year: "2024", TMDBID: 1002, Quality: "1080p", RequestID: "request", Rule: rule}
	opts, _, _ := s.movieOptions(t.Context(), q)
	if len(opts.Items) != 1 || adds.Load() != 0 {
		t.Fatalf("preview: %v", opts.Skipped)
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: q.Quality, ClientID: client, ClientRevision: 1, ReleaseID: opts.Items[0].ID}}
	result := s.dispatch(t.Context(), in)
	if result.Status != "submitted" || adds.Load() != 1 || result.ClientBinding != rule.ClientBinding {
		t.Fatal(result.Status, result.Message)
	}
	lookup := contract.TransferLookup{ClientID: client, ClientBinding: result.ClientBinding, ClientRevision: 1, Hash: result.Hash}
	s = open()
	outage.Store(true)
	if f := s.transferFile(t.Context(), lookup); f.Status != "unavailable" {
		t.Fatal(f.Status)
	}
	outage.Store(false)
	s = open()
	if f := s.transferFile(t.Context(), lookup); f.Status != "ready" || !f.Usenet || f.Directory != "/done" || f.Path != "job" {
		t.Fatal(f.Status)
	}
	if repeat := s.dispatch(t.Context(), in); repeat.Status != "blocked" || !strings.Contains(repeat.Message, "queue or history") || adds.Load() != 1 {
		t.Fatal("expected history to block duplicate submission", repeat.Status, repeat.Message)
	}
}
