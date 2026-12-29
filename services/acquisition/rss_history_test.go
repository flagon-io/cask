package acquisition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestRSSHistory(t *testing.T) {
	var phase, reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.URL.RequestURI() != "/feed?apikey=fixture-key" {
			t.Error("unexpected feed request")
			w.WriteHeader(400)
			return
		}
		stage := phase.Load()
		if stage == 2 {
			w.WriteHeader(403)
			return
		}
		if stage == 3 {
			fmt.Fprint(w, "<rss><channel><item>")
			return
		}
		fmt.Fprint(w, "<rss><channel>")
		if stage == 0 || stage == 4 {
			seeds := 20
			if stage == 4 {
				seeds = 0
			}
			fmt.Fprintf(w, "<item><title>The.Movie.2026.1080p.WEB</title><link>magnet:?xt=urn:btih:%040x</link><size>321</size><seeds>%d</seeds></item>", 1, seeds)
		}
		if stage == 0 {
			fmt.Fprintf(w, "<item><title>Show.S02.COMPLETE.1080p.WEB</title><infoHash>%040x</infoHash><enclosure url=\"/pack.torrent?ticket=private-ticket\"/><size>654</size><seeds>9</seeds></item>", 2)
		}
		if stage == 5 {
			fmt.Fprintf(w, "<item><title>Other.Movie.2026.1080p.WEB</title><infoHash>%040x</infoHash><enclosure url=\"/pack.torrent?ticket=private-ticket\"/><size>987</size><seeds>7</seeds></item>", 3)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	id, _ := ident.NewV7()
	days := 7
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: adapter.TorrentRSS, URL: srv.URL + "/feed", Name: "RSS", Enabled: true, Secret: "fixture-key", RSSHistoryDays: &days}}
	if _, err := s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	c, _ := s.connection(id)
	page, err := s.feedPage(t.Context(), contract.FeedQuery{Kind: "movie", SourceBinding: c.binding()})
	if err != nil || len(page.Items) != 2 || reads.Load() != 1 {
		t.Fatal("capture", err, page)
	}
	if fi, err := os.Stat(s.rssPath(id)); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
		t.Fatal("unsafe history file", err)
	}
	phase.Store(1)
	s = open()
	page, err = s.feedPage(t.Context(), contract.FeedQuery{Kind: "series", SourceBinding: c.binding()})
	if err != nil || len(page.Items) != 0 || page.More {
		t.Fatal("replayed old announcements")
	}
	q := contract.MovieSearch{RequestID: "test", Title: "The Movie", Year: "2026", Quality: "1080p"}
	out, _, _ := s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 1 || out.Items[0].RSSLastSeen == "" || out.Items[0].Seeders != 20 || reads.Load() != 3 {
		t.Fatal("movie did not survive restart", out)
	}
	rows, more, err := s.search(t.Context(), c, "Show", 0, 20, 0)
	if err != nil || more || len(rows) != 1 || rows[0].RSSLastSeen == "" {
		t.Fatal("manual search did not recover the pack", rows, err)
	}
	resp, _ := json.Marshal([]any{out, rows, page, s.Connections()})
	for _, sensitive := range []string{"private-ticket", "fixture-key", "magnet:", "pack.torrent", fmt.Sprintf("%040x", 2)} {
		if bytes.Contains(resp, []byte(sensitive)) {
			t.Fatal("private target exposed")
		}
	}
	for _, stage := range []int32{2, 3} {
		phase.Store(stage)
		out, _, _ = s.searchReleases(t.Context(), q, "")
		if out.Unavailable != 1 || len(out.Items) != 0 {
			t.Fatal("used history after a failed refresh")
		}
	}
	phase.Store(4)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 0 {
		t.Fatal("archived seed count overrode zero live seeders")
	}
	phase.Store(5)
	rows, _, err = s.search(t.Context(), c, "Show", 0, 20, 0)
	if err != nil || len(rows) != 0 {
		t.Fatal("reused an enclosure after the listing changed")
	}
	phase.Store(1)
	out, _, _ = s.searchReleases(t.Context(), q, "")
	if len(out.Items) != 0 {
		t.Fatal("retained superseded listing")
	}
	in.Revision = c.Revision
	in.Secret = ""
	in.Name = "Renamed"
	in.RSSHistoryDays = nil
	saved, err := s.Put(id, in)
	if err != nil || saved.RSSHistoryDays != 7 {
		t.Fatal("edit", err)
	}
	if _, err = os.Stat(s.rssPath(id)); !os.IsNotExist(err) {
		t.Fatal("did not clear old history")
	}
	if _, err = s.rememberRSS(t.Context(), c, nil, true, time.Now()); err == nil {
		t.Fatal("old response repopulated edited source")
	}
	s = open()
	c, _ = s.connection(id)
	rows, _, err = s.search(t.Context(), c, "Other", 0, 20, 0)
	if err != nil || len(rows) != 0 {
		t.Fatal("old revision reused")
	}
	if err = s.Delete(id, c.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.rssPath(id)); !os.IsNotExist(err) {
		t.Fatal("did not clear deleted source")
	}
}

func TestRSSRetention(t *testing.T) {
	s, _ := Open("")
	id, _ := ident.NewV7()
	days := 31
	cfg := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: adapter.TorrentRSS, URL: "https://fixture.invalid/rss", Name: "RSS", Enabled: true, RSSHistoryDays: &days}}
	if _, err := s.Put(id, cfg); err == nil {
		t.Fatal("accepted excessive retention")
	}
	days = 1
	cfg.Kind = "torznab"
	if _, err := s.Put(id, cfg); err == nil {
		t.Fatal("accepted non RSS source")
	}
	cfg.Kind = adapter.TorrentRSS
	if _, err := s.Put(id, cfg); err != nil {
		t.Fatal(err)
	}
	c, _ := s.connection(id)
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC)
	var live []adapter.Release
	size, seeds := int64(123), 10
	for _, origin := range []string{"https://fixture.invalid", "https://other.invalid"} {
		live = append(live, adapter.Release{Identity: strings.Repeat("1", 63) + fmt.Sprint(len(live)), Title: "Show.S02E01", SizeBytes: &size, Seeders: &seeds, TorrentURL: origin + "/item.torrent"})
	}
	if _, err := s.rememberRSS(t.Context(), c, live, false, start); err != nil {
		t.Fatal(err)
	}
	items, err := s.rememberRSS(t.Context(), c, nil, true, start.Add(23*time.Hour))
	if err != nil || len(items) != 1 || items[0].TorrentURL != live[0].TorrentURL {
		t.Fatal("enclosure origin", err)
	}
	items, err = s.rememberRSS(t.Context(), c, nil, true, start.Add(24*time.Hour))
	if err != nil || len(items) != 0 || len(s.rssHistory[id].Entries) != 0 {
		t.Fatal("reading history extended its expiry")
	}
}
