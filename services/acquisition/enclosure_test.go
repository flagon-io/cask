package acquisition

import (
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

func TestRSSMetainfoSelection(t *testing.T) {
	const title = "The.Movie.2026.1080p.WEB"
	var reads, version, count atomic.Int32
	count.Store(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() == "/recent?apikey=private-token" {
			fmt.Fprint(w, "<rss><channel>")
			for i := range count.Load() {
				fmt.Fprintf(w, `<item><title>%s</title><enclosure url="/%d.torrent?signature=signed"/><size>321</size><seeds>7</seeds></item>`, title, i)
			}
			fmt.Fprint(w, "</channel></rss>")
			return
		}
		if r.URL.RawQuery != "signature=signed" || r.Method != "GET" {
			t.Error("unexpected metainfo request")
		}
		reads.Add(1)
		name := title + ".mkv"
		if version.Load() == 2 {
			name = "Wrong.Movie.2026.1080p.WEB.mkv"
		}
		fmt.Fprintf(w, "d4:infod6:lengthi321e4:name%d:%s12:piece lengthi16384e6:pieces20:%020dee", len(name), name, version.Load())
	}))
	defer server.Close()
	setup := func(limit int) *Service {
		s, _ := Open("")
		id, _ := ident.NewV7()
		config := contract.AcquisitionConnectionConfig{Kind: "torrent_rss", Name: "Direct", Enabled: true, URL: server.URL + "/recent", Secret: "private-token", HourlyQueries: limit}
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := setup(0)
	page, err := s.feedPage(t.Context(), contract.FeedQuery{Kind: "movie", SourceBinding: s.movieEndpoints().Sources[0].Binding})
	if err != nil || len(page.Items) != 1 || reads.Load() != 0 || page.Items[0].Mirror != "" {
		t.Fatal("feed attempted metainfo resolution", err)
	}
	q := contract.MovieSearch{RequestID: "test", Title: "The Movie", Year: "2025", Quality: "1080p"}
	s.searchReleases(t.Context(), q, "")
	if reads.Load() != 0 {
		t.Fatal("fetched before matching year")
	}
	q.Year = "2026"
	out, _, _ := s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 1 || reads.Load() != 1 {
		t.Fatal(out)
	}
	data, _ := json.Marshal([]any{page, out})
	if strings.Contains(string(data), "signed") || strings.Contains(string(data), "private-token") {
		t.Fatal("exposed enclosure")
	}
	selected := out.Items[0].ID
	version.Store(1)
	out, targets, _ := s.searchReleases(t.Context(), q, selected)
	if len(out.Items) != 1 || out.Items[0].ID == selected || targets[selected].torrentURL != "" {
		t.Fatal("swapped metainfo retained selection")
	}
	version.Store(2)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 0 {
		t.Fatal("accepted different title")
	}
	version.Store(0)
	count.Store(10)
	reads.Store(0)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if reads.Load() != 8 || !out.SearchLimited {
		t.Fatal("unbounded reads", reads.Load())
	}
	s = setup(2)
	reads.Store(0)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if reads.Load() != 1 || out.Unavailable != 1 || len(out.Items) != 0 {
		t.Fatal("budget bypass", reads.Load(), out)
	}
}
