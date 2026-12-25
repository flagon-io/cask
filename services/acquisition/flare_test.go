package acquisition

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestFeedRouting(t *testing.T) {
	var calls atomic.Int32
	var direct atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		direct.Add(1)
		fmt.Fprint(w, `<rss><channel/></rss>`)
	}))
	defer target.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Cmd     string `json:"cmd"`
			URL     string `json:"url"`
			Timeout int    `json:"maxTimeout"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if r.Method != "POST" || r.URL.RequestURI() != "/proxy/v1" || r.Header.Get("Content-Type") != "application/json" || d.Decode(&req) != nil || req.Cmd != "request.get" || req.Timeout < 1 || req.Timeout > 30000 {
			t.Error("unexpected proxy command")
			w.WriteHeader(400)
			return
		}
		u, err := url.Parse(req.URL)
		if err != nil || !strings.HasPrefix(req.URL, target.URL+"/api?") || u.Query().Get("apikey") != "secret&key" {
			t.Error("source identity")
			return
		}
		result := `<caps><searching><search available="yes"/></searching></caps>`
		if u.Query().Get("t") == "search" {
			query := u.Query().Get("q")
			category, ok := map[string]string{"A & B": "42", "Test 01x03": "5000", "Test 2026": "2000"}[query]
			if !ok || category != u.Query().Get("cat") {
				t.Error("wrong query or category")
			}
			result = fmt.Sprintf(`<html><body><div id="webkit-xml-viewer-source-xml"><rss><channel><item><title>%s.1080p</title><link>magnet:?xt=urn:btih:%s</link><size>1500000000</size><attr name="seeders" value="5"/></item></channel></rss></div></body></html>`, strings.ReplaceAll(query, "&", "&amp;"), strings.Repeat("f", 40))
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "solution": map[string]any{"url": req.URL, "status": 200, "response": result, "cookies": []string{"private-cookie"}}})
	}))
	defer proxy.Close()
	path := filepath.Join(t.TempDir(), "acquisition.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	input := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torznab", Name: "Main", Enabled: true, URL: target.URL + "/api", Secret: "secret&key", FlareSolverrURL: proxy.URL + "/proxy/v1/", MovieCategory: 2000, SeriesCategory: 5000, EpisodeQuery: "01x02"}}
	if _, err := s.Put(id, input); err != nil {
		t.Fatal(err)
	}
	put(t, s, "newznab", target.URL+"/other", "", "")
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Probe(t.Context(), id)
	if err != nil || !p.Reachable || p.Capabilities == nil || !p.Capabilities.Search {
		t.Fatal(p, err)
	}
	out, err := s.Search(t.Context(), "A & B", "", 42, 25, 0)
	if err != nil || len(out.Items) != 1 || out.Items[0].Title != "A & B.1080p" || len(out.Sources) != 2 {
		t.Fatal(out, err)
	}
	response, _ := json.Marshal([]any{out, p, s.Connections()})
	if strings.Contains(string(response), "secret\\u0026key") || strings.Contains(string(response), "secret%26key") || strings.Contains(string(response), "private-cookie") {
		t.Fatal("private response exposed")
	}
	for _, episode := range []int{0, 3} {
		q := contract.MovieSearch{Title: "Test", Year: "2026", TMDBID: 1, Quality: "1080p", RequestID: "test"}
		if episode > 0 {
			q.Episode = episode
			q.Season = 1
		}
		opts, _, _ := s.movieOptions(t.Context(), q)
		if len(opts.Items) != 1 || opts.Unavailable != 0 {
			t.Fatal(opts)
		}
	}
	if calls.Load() != 4 || direct.Load() != 1 {
		t.Fatal("unexpected fanout")
	}
	input.Revision = 1
	input.Secret = ""
	input.FlareSolverrURL = proxy.URL + "/other"
	if _, err := s.Put(id, input); err == nil {
		t.Error("saved key forwarded to new proxy")
	}
	input.Secret = "new-key"
	if _, err := s.Put(id, input); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidFeedOptions(t *testing.T) {
	s, _ := Open("")
	for _, config := range []contract.AcquisitionConnectionConfig{
		{Kind: "torznab", FlareSolverrURL: "https://user:key@proxy.invalid"},
		{Kind: "newznab", FlareSolverrURL: "http://proxy.invalid?secret=x"},
		{Kind: "torznab", FlareSolverrURL: "file:///tmp"},
		{Kind: "deluge", Secret: "fixture", FlareSolverrURL: "https://proxy.invalid"},
		{Kind: "torznab", MovieCategory: 10000000},
		{Kind: "newznab", SeriesCategory: -1},
		{Kind: "torznab", EpisodeQuery: "arbitrary"},
		{Kind: "deluge", Secret: "fixture", EpisodeQuery: "1x02"},
	} {
		config.Name = "Source"
		config.URL = "http://fixture.invalid"
		id, _ := ident.NewV7()
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err == nil {
			t.Error("invalid option accepted")
		}
	}
}
