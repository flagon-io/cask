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
	for _, kind := range []string{"torrent_rss", "torznab"} {
		t.Run(kind+"/public", func(t *testing.T) { checkRSSMetainfoSelection(t, kind, false) })
		t.Run(kind+"/private", func(t *testing.T) { checkRSSMetainfoSelection(t, kind, true) })
	}
}
func checkRSSMetainfoSelection(t *testing.T, kind string, private bool) {
	origin := "https://tracker.example"
	const title = "The.Movie.2026.1080p.WEB"
	var reads, version, count atomic.Int32
	count.Store(1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/recent" && r.URL.Query().Get("apikey") == "private-token" {
			fmt.Fprint(w, "<rss><channel>")
			for i := range count.Load() {
				if kind == "torznab" {
					fmt.Fprintf(w, `<item><guid>result-%d</guid><title>%s</title><enclosure type="application/x-bittorrent" url="/download/%d?signature=signed"/><attr name="size" value="321"/><attr name="seeders" value="7"/></item>`, i, title, i)
					continue
				}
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
		announce, flag := "", ""
		if private {
			url := origin + "/announce?token=tracker-secret"
			if version.Load() == 3 {
				url = "https://other.example/announce"
			}
			announce = fmt.Sprintf("8:announce%d:%s", len(url), url)
			if version.Load() != 4 {
				flag = "7:privatei1e"
			}
		}
		fmt.Fprintf(w, "d%s4:infod6:lengthi321e4:name%d:%s12:piece lengthi16384e6:pieces20:%020d%see", announce, len(name), name, version.Load(), flag)
	}))
	defer server.Close()
	setup := func(limit int, inspect bool) *Service {
		s, _ := Open("")
		id, _ := ident.NewV7()
		config := contract.AcquisitionConnectionConfig{Kind: kind, Name: "Direct", Enabled: true, URL: server.URL + "/recent", Secret: "private-token", HourlyQueries: limit}
		if private {
			config.PrivateTrackerOrigin = &origin
		}
		if private || kind == "torznab" {
			config.InspectPrivateEnclosures = &inspect
		}
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if private || kind == "torznab" {
		disabled := setup(0, false)
		out, _, _ := disabled.searchReleases(t.Context(), contract.MovieSearch{RequestID: "test", Title: "The Movie", Year: "2026", Quality: "1080p"}, "")
		if len(out.Items) != 0 || reads.Load() != 0 {
			t.Fatal("file fetched without permission")
		}
	}
	s := setup(0, true)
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
	if strings.Contains(string(data), "signed") || strings.Contains(string(data), "private-token") || strings.Contains(string(data), "tracker-secret") {
		t.Fatal("exposed enclosure")
	}
	selected := out.Items[0].ID
	out, targets, _ := s.searchReleases(t.Context(), q, selected)
	target := targets[selected]
	if len(out.Items) != 1 || out.Items[0].ID != selected || !target.viaFile || target.torrentURL == "" || len(target.hash) != 40 || target.size != 321 || reads.Load() != 2 {
		t.Fatal("unchanged file did not survive the dispatch recheck")
	}
	version.Store(1)
	out, targets, _ = s.searchReleases(t.Context(), q, selected)
	if len(out.Items) != 1 || out.Items[0].ID == selected || targets[selected].torrentURL != "" {
		t.Fatal("swapped metainfo retained selection")
	}
	version.Store(2)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 0 {
		t.Fatal("accepted different title")
	}
	if private {
		for _, v := range []int32{3, 4} {
			version.Store(v)
			out, _, _ = s.searchReleases(t.Context(), q, "")
			if len(out.Items) != 0 {
				t.Fatal("accepted untrusted tracker or non-private torrent", v)
			}
		}
	}
	version.Store(0)
	count.Store(10)
	reads.Store(0)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if reads.Load() != 8 || !out.SearchLimited {
		t.Fatal("unbounded reads", reads.Load())
	}
	s = setup(2, true)
	reads.Store(0)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if reads.Load() != 1 || out.Unavailable != 1 || len(out.Items) != 0 {
		t.Fatal("budget bypass", reads.Load(), out)
	}
}
