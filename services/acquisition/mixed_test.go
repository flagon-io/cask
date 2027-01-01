package acquisition

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestMixedProtocolDispatch(t *testing.T) {
	var adds, wrong atomic.Int32
	hash := strings.Repeat("a", 40)
	published := time.Now().UTC().Add(-time.Hour).Format(time.RFC1123Z)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/torrent":
			fmt.Fprintf(w, `<rss><channel><item><title>Show.S01E03.1080p.BLURAY</title><link>magnet:?xt=urn:btih:%s</link><size>1073741824</size><attr name="seeders" value="20"/><pubDate>%s</pubDate></item></channel></rss>`, hash, published)
		case "/nzb":
			if r.URL.Query().Get("t") == "get" {
				wrong.Add(1)
				w.WriteHeader(400)
				return
			}
			fmt.Fprintf(w, `<rss><channel><item><title>Show.S01E03.1080p.WEB</title><enclosure url="/nzb?t=get&amp;id=1"/><size>1073741824</size><pubDate>%s</pubDate></item></channel></rss>`, published)
		case "/deluge/json":
			var rpc struct{ Method string }
			if json.NewDecoder(r.Body).Decode(&rpc) != nil {
				t.Error("bad rpc")
				return
			}
			var result any = true
			switch rpc.Method {
			case "auth.login":
				w.Header().Set("Set-Cookie", "_session_id=fixture")
			case "web.connected":
			case "core.get_session_state":
				result = []string{}
			case "core.add_torrent_magnet":
				adds.Add(1)
				result = hash
			default:
				t.Error(rpc.Method)
			}
			json.NewEncoder(w).Encode(map[string]any{"result": result, "id": 1})
		default:
			wrong.Add(1)
			w.WriteHeader(400)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, cfg := range []contract.AcquisitionConnectionConfig{
		{Kind: "torznab", Name: "torrent", URL: srv.URL + "/torrent"},
		{Kind: "newznab", Name: "nzb", URL: srv.URL + "/nzb"},
		{Kind: "deluge", Name: "deluge", URL: srv.URL + "/deluge"},
		{Kind: "sabnzbd", Name: "sab", URL: srv.URL + "/sab", AllowSubmissions: true},
	} {
		id, _ := ident.NewV7()
		ids[cfg.Name] = id
		cfg.Secret, cfg.Enabled = "fixture", true
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := s.movieEndpoints()
	bind := map[string]string{}
	for _, v := range append(endpoints.Sources, endpoints.Clients...) {
		bind[v.Name] = v.Binding
	}
	rule := &contract.MovieRule{SourceBinding: bind["nzb"], ClientBinding: bind["sab"], AdditionalSources: []contract.SourcePreference{{Binding: bind["torrent"]}}, AlternateClient: &contract.ProtocolClient{Binding: bind["deluge"], Protocol: "torrent"}, QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10, ScoreBluray: 5}}
	q := contract.MovieSearch{RequestID: "episode", Title: "Show", Year: "2026", TMDBID: 1, Season: 1, Episode: 3, Quality: "1080p", Rule: rule}
	search := func() contract.MovieOptions { opts, _, _ := s.movieOptions(t.Context(), q); return opts }
	if !rule.Compatible(endpoints) {
		t.Fatal("invalid fixture")
	}
	if opts := search(); len(opts.Items) != 2 || opts.Items[0].Protocol != "torrent" || len(opts.Clients) != 2 {
		t.Fatal(opts)
	}
	q.StreamOnly = true
	if opts := search(); len(opts.Items) != 1 || opts.Items[0].Protocol != "torrent" || opts.Sources != 2 || len(opts.Clients) != 2 {
		t.Fatal("stream selection should skip Usenet while preserving rule bindings", opts)
	}
	q.StreamOnly = false
	rule.AdditionalSources[0].WaitMinutes = 15
	if opts := search(); !opts.WaitSupported || opts.PendingWaitMinutes != 15 || len(opts.Items) != 1 || opts.Items[0].Protocol != "usenet" {
		t.Fatal("preferred source should win", opts)
	}
	rule.TorrentDelay = 120
	if opts := search(); len(opts.Items) != 1 || opts.Items[0].Protocol != "usenet" || opts.RetryAt == "" || opts.PendingWaitMinutes != 0 {
		t.Fatal(opts)
	}
	rule.TorrentDelay = 0
	rule.UsenetDelay = 120
	q.WaitedMinutes = 15
	opts := search()
	if len(opts.Items) != 1 || opts.Items[0].Protocol != "torrent" {
		t.Fatal(opts)
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: "1080p", ReleaseID: opts.Items[0].ID, ClientID: ids["sab"], ClientRevision: 1}}
	if got := s.dispatch(t.Context(), in); got.Status != "blocked" || wrong.Load() != 0 || adds.Load() != 0 {
		t.Fatal("wrong client", got)
	}
	in.Selection.ClientID = ids["deluge"]
	in.DispatchID, _ = ident.NewV7()
	in.Search.WaitedMinutes = 14
	if got := s.dispatch(t.Context(), in); got.Status != "blocked" || adds.Load() != 0 {
		t.Fatal("early fallback", got)
	}
	in.Search.WaitedMinutes = 15
	got := s.dispatch(t.Context(), in)
	if got.Status != "submitted" || got.ClientBinding != bind["deluge"] || got.Hash != hash || adds.Load() != 1 {
		t.Fatal(got)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if replay := s.dispatch(t.Context(), in); replay.Hash != hash || replay.ClientBinding != got.ClientBinding || adds.Load() != 1 {
		t.Fatal("replayed submission", replay)
	}
	in.DispatchID, _ = ident.NewV7()
	rule.AlternateClient.Binding = strings.Repeat("e", 64)
	if got := s.dispatch(t.Context(), in); got.Status != "blocked" || adds.Load() != 1 || wrong.Load() != 0 {
		t.Fatal("unbound client", got)
	}
}
