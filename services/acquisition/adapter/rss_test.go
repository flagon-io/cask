package adapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func directRSS(t *testing.T) *indexerAdapter {
	t.Helper()
	registry, err := NewRegistry(Builtins()...)
	if err != nil {
		t.Fatal(err)
	}
	driver, def, ok := registry.Get(TorrentRSS)
	if !ok || len(def.Capabilities) != 1 || def.Capabilities[0] != SearchCapability {
		t.Fatal("unexpected capabilities")
	}
	return driver.(*indexerAdapter)
}

func TestDirectFeed(t *testing.T) {
	s := directRSS(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/feed?apikey=key%2Bvalue" {
			t.Error("unexpected request")
			w.WriteHeader(400)
			return
		}
		fmt.Fprint(w, `<rss version="2.0" xmlns:torrent="urn:fixture"><channel>
 <item><title>Other</title><link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link></item>
 <item><title>My.Show.S01E02.1080p</title><torrent:magnetURI>magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb&amp;tr=http://private.invalid</torrent:magnetURI><torrent:contentLength>1001</torrent:contentLength><torrent:seeds>12</torrent:seeds></item>
 <item><title>My Show repeated</title><link>magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb</link></item>
 <item><title>My Show S01E03</title><torrent:infoHash>cccccccccccccccccccccccccccccccccccccccc</torrent:infoHash><size>2025</size><enclosure url="files/3.torrent?signature=abc" length="150"/></item>
 </channel></rss>`)
	}))
	defer srv.Close()
	c := Connection{URL: srv.URL + "/feed", Secret: "key+value"}
	caps, err := s.Capabilities(t.Context(), c)
	if err != nil || !caps.Search {
		t.Fatal(err)
	}
	p, err := s.Page(t.Context(), c, "my show", nil, nil, 1, 0)
	if err != nil || !p.More || len(p.Items) != 1 || p.NextOffset != 1 {
		t.Fatal("first page", err)
	}
	item := p.Items[0]
	if item.Magnet != "magnet:?xt=urn:btih:"+strings.Repeat("b", 40) || *item.SizeBytes != 1001 || *item.Seeders != 12 {
		t.Fatal("bad magnet")
	}
	p, err = s.Page(t.Context(), c, "my show", nil, nil, 1, 1)
	if err != nil || p.More || len(p.Items) != 1 || p.Items[0].TorrentURL != srv.URL+"/files/3.torrent?signature=abc" || *p.Items[0].SizeBytes != 2025 {
		t.Fatal("file page", err)
	}
	recent, more, err := s.Recent(t.Context(), c, nil, 50, 0)
	if err != nil || more || len(recent) != 3 || recent[1].Identity != item.Identity {
		t.Fatal("feed identity", err)
	}
	c.PrivateTrackerOrigin = "https://tracker.example"
	recent, _, err = s.Recent(t.Context(), c, nil, 50, 0)
	if err != nil || len(recent) != 1 || recent[0].Magnet != "" || recent[0].TorrentURL == "" {
		t.Fatal("private feed accepted bare magnet")
	}
}

func TestRSSRejectsUnsupported(t *testing.T) {
	s := directRSS(t)
	for _, body := range []string{
		`<rss><channel><item><title>Show</title><size>123</size><enclosure url="https://other.invalid/file.torrent"/></item></channel></rss>`,
		`<rss><channel><item><title>Show</title><size>123</size><enclosure url="/details"/></item></channel></rss>`,
		`<rss><channel><item><title>Show</title><size>123</size><infoHash>invalid</infoHash><enclosure url="/file.torrent"/></item></channel></rss>`,
		`<rss><channel><item><title>Show</title><link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link><size>123</size><contentLength>456</contentLength></item></channel></rss>`,
		"<html/>", "<rss></rss>", "<rss><channel><response/></channel></rss>",
		"<rss><channel>" + strings.Repeat("<item/>", 5001) + "</channel></rss>",
		`<rss><channel><item><title>Show</title><link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link><infoHash>bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb</infoHash></item></channel></rss>`,
		`<rss><channel><item><title>Show</title><infoHash>aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</infoHash><size>12</size><enclosure url="https://other.invalid/show.torrent"/></item></channel></rss>`,
		`<rss><channel><item><title>Show</title><infoHash>aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</infoHash><enclosure url="/file.torrent" length="123"/></item></channel></rss>`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				t.Error("unexpected query")
			}
			fmt.Fprint(w, body)
		}))
		_, err := s.Capabilities(t.Context(), Connection{URL: srv.URL})
		srv.Close()
		if err == nil {
			t.Fatal("accepted invalid feed")
		}
	}
}

func TestPublicEnclosureRequiresVerifiedNameAndSize(t *testing.T) {
	for _, info := range []string{movieInfo, packInfo} {
		data := []byte("d4:info" + info + "e")
		file, err := checkTorrent(data, "", 7, Connection{}, "Demo")
		if err != nil || file.hash != testInfoHash(info) {
			t.Fatal("expected swarm identity")
		}
		if _, err := verifyTorrentForSource(data, "", 7, Connection{}); err == nil {
			t.Fatal("unbound submission")
		}
		if _, err := checkTorrent(data, "", 6, Connection{}, "Demo"); err == nil {
			t.Fatal("accepted size change")
		}
		if _, err := checkTorrent(data, "", 7, Connection{}, "Other"); err == nil {
			t.Fatal("accepted title change")
		}
	}
	row := xmlRelease{Title: "Demo", Size: "7"}
	row.Enclosure.URL = "/file.torrent"
	if normalizeTorrentItem(Connection{URL: "https://feed.invalid/", PrivateTrackerOrigin: "https://tracker.invalid"}, &row) {
		t.Fatal("unbound private enclosure")
	}
}
