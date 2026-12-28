package acquisition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestRecentFeedReadOnlyAndScoped(t *testing.T) {
	for _, kind := range []string{"torznab", "newznab"} {
		t.Run(kind, func(t *testing.T) {
			var reads atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads.Add(1)
				query := r.URL.Query()
				if r.Method != "GET" || query.Get("t") != "search" || query.Has("q") || query.Get("limit") != "50" || query.Get("offset") != "50" || query.Get("apikey") != "private-token" {
					t.Error("bad recent releases query")
				}
				if kind == "torznab" && query.Get("cat") != "5000,5040,5070" {
					t.Error("lost series category")
				}
				fmt.Fprint(w, `<rss><channel><item><title>Show.S01E03.1080p private-token</title><guid>https://private.invalid/key</guid><link>https://private.invalid/file</link><attr name="tmdbid" value="23"/><attr name="infohash" value="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"/></item></channel></rss>`)
			}))
			defer upstream.Close()
			s, _ := Open("")
			id, _ := ident.NewV7()
			config := contract.AcquisitionConnectionConfig{Name: "Source", Enabled: true, Kind: kind, URL: upstream.URL, Secret: "private-token"}
			if kind == "torznab" {
				config.SeriesCategory = 5000
				config.AdditionalSeriesCategories = []int{5070, 5040}
				config.MovieCategory = 2000
			}
			if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
				t.Fatal(err)
			}
			q := contract.FeedQuery{SourceBinding: s.movieEndpoints().Sources[0].Binding, Kind: "series", Offset: 50}
			request := func(token string) *httptest.ResponseRecorder {
				b, _ := json.Marshal(q)
				r := httptest.NewRequest("POST", "/v1/movie/feed", bytes.NewReader(b))
				r.Header.Set("Authorization", "Bearer "+token)
				w := httptest.NewRecorder()
				s.Handler(strings.Repeat("i", 40)).ServeHTTP(w, r)
				return w
			}
			if request("invalid").Code == 200 || reads.Load() != 0 {
				t.Fatal("unauthenticated feed read")
			}
			w := request(strings.Repeat("i", 40))
			var page contract.FeedPage
			if w.Code != 200 || strings.Contains(w.Body.String(), "private") || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || len(page.Items[0].Key) != 64 || page.Items[0].TMDBID != 23 {
				t.Fatal("missing feed item or credential exposure", w.Code)
			}
			if len(page.Items[0].Mirror) != 64 || strings.Contains(w.Body.String(), strings.Repeat("a", 40)) {
				t.Fatal("missing or unsafe mirror")
			}
			q.Offset = 200
			if request(strings.Repeat("i", 40)).Code != 400 {
				t.Fatal("unbounded page")
			}
			q.Offset = 0
			q.SourceBinding = strings.Repeat("a", 64)
			if request(strings.Repeat("i", 40)).Code != 409 || reads.Load() != 1 {
				t.Fatal("read from stale source")
			}
		})
	}
}

func TestFeedPageLimitPerSource(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("offset") != "950" {
			t.Error("incorrect page offset")
		}
		fmt.Fprint(w, "<rss><channel/></rss>")
	}))
	defer upstream.Close()
	path := t.TempDir() + "/sources.json"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	config := contract.AcquisitionConnectionConfig{Name: "Releases", Enabled: true, Kind: "torznab", URL: upstream.URL, Secret: "test"}
	for _, pages := range []int{-1, 21} {
		config.FeedPages = pages
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err == nil {
			t.Fatal("accepted invalid page limit", pages)
		}
	}
	config.FeedPages = 20
	config.Kind = "deluge"
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err == nil {
		t.Fatal("accepted feed settings on a client")
	}
	config.Kind = "torznab"
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	q := contract.FeedQuery{SourceBinding: s.movieEndpoints().Sources[0].Binding, Kind: "series", Offset: 950}
	page, err := s.feedPage(t.Context(), q)
	if err != nil || page.PageLimit != 20 {
		t.Fatal("last page after restart", page, err)
	}
	q.Offset = 1000
	if _, err := s.feedPage(t.Context(), q); err == nil || calls.Load() != 1 {
		t.Fatal("queried past the configured limit")
	}
}

func TestResumableFeedPageLimits(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("offset") != "450" {
			t.Error("incorrect continuation")
		}
		fmt.Fprint(w, "<rss><channel/></rss>")
	}))
	defer upstream.Close()
	path := t.TempDir() + "/state.json"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	config := contract.AcquisitionConnectionConfig{Name: "News", Enabled: true, Kind: "deluge", URL: upstream.URL, Secret: "test", ResumeFeed: true}
	if _, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err == nil {
		t.Fatal("accepted backfill on client")
	}
	config.Kind = "newznab"
	config.FeedPages = 2
	if _, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	q := contract.FeedQuery{SourceBinding: s.movieEndpoints().Sources[0].Binding, Kind: "movie", Offset: 450}
	page, err := s.feedPage(t.Context(), q)
	if err != nil || !page.Resume || page.PageLimit != 2 {
		t.Fatal(page, err)
	}
	q.Offset = 500
	if _, err = s.feedPage(t.Context(), q); err == nil || calls.Load() != 1 {
		t.Fatal("queried beyond five windows")
	}
}

func TestCrossSourceFeedIdentity(t *testing.T) {
	for _, kind := range []string{"torznab", "newznab"} {
		t.Run(kind, func(t *testing.T) {
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name, attr := "Show.S01E02.1080p", `<attr name="infohash" value="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"/>`
				if strings.HasPrefix(r.URL.Path, "/mirror") {
					name, attr = "SHOW S01E02 1080P", `<attr name="magneturl" value="magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"/>`
				}
				fmt.Fprintf(w, `<rss><channel><item><title>%s</title><guid>%s</guid>%s</item><item><title>Show.S01E02.720p</title><guid>second</guid></item></channel></rss>`, name, r.URL.Path, attr)
			}))
			defer up.Close()
			s, _ := Open("")
			for _, name := range []string{"origin", "mirror"} {
				id, _ := ident.NewV7()
				cfg := contract.AcquisitionConnectionConfig{Name: name, Kind: kind, Enabled: true, Secret: "private-token", URL: up.URL + "/" + name}
				if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err != nil {
					t.Fatal(err)
				}
			}
			var rows []contract.FeedNotice
			for _, src := range s.movieEndpoints().Sources {
				p, err := s.feedPage(t.Context(), contract.FeedQuery{SourceBinding: src.Binding, Kind: "series"})
				if err != nil || len(p.Items) != 2 {
					t.Fatal(err)
				}
				if p.Items[0].Mirror == "" || p.Items[0].Mirror == p.Items[1].Mirror || (kind == "torznab" && p.Items[1].Mirror != "") {
					t.Fatal("ambiguous release")
				}
				rows = append(rows, p.Items[0])
			}
			if len(rows) != 2 || rows[0].Key == rows[1].Key || rows[0].Mirror != rows[1].Mirror {
				t.Fatal("mismatched mirror")
			}
		})
	}
}

func TestDirectRSSFeedAndSearch(t *testing.T) {
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.URL.RequestURI() != "/recent?apikey=private-token" || r.Method != "GET" {
			t.Error("unexpected feed request")
		}
		fmt.Fprint(w, "<rss><channel>")
		for i := 1; i <= 63; i++ {
			fmt.Fprintf(w, "<item><title>The.Movie.2026.1080p.WEB</title><link>magnet:?xt=urn:btih:%040x</link><size>321</size><seeds>%d</seeds></item>", i, i)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer server.Close()
	s, _ := Open("")
	id, _ := ident.NewV7()
	config := contract.AcquisitionConnectionConfig{Kind: "torrent_rss", Name: "Direct", Enabled: true, URL: server.URL + "/recent", Secret: "private-token", SearchPages: 2}
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
		t.Fatal(err)
	}
	binding := s.movieEndpoints().Sources[0].Binding
	page, err := s.feedPage(t.Context(), contract.FeedQuery{Kind: "movie", SourceBinding: binding, Offset: 50})
	if err != nil || len(page.Items) != 13 || page.More || reads.Load() != 1 {
		t.Fatal("missing recent page", err, len(page.Items))
	}
	q := contract.MovieSearch{RequestID: "test", Title: "The Movie", Year: "2026", Quality: "1080p"}
	out, _, _ := s.searchReleases(t.Context(), q, "")
	if reads.Load() != 2 || len(out.Items) != 63 || out.SearchLimited || out.Items[0].Seeders != 63 {
		t.Fatal("unexpected search", reads.Load(), len(out.Items))
	}
	b, _ := json.Marshal([]any{out, page})
	if bytes.Contains(b, []byte("private-token")) || bytes.Contains(b, []byte("magnet:")) {
		t.Fatal("private target returned")
	}
	q.Year = "2025"
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 0 || reads.Load() != 3 {
		t.Fatal("year mismatch or stale search")
	}
}
