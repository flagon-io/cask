package adapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCookieFeedAndEnclosure(t *testing.T) {
	const cookie = "uid=27; session=fixture+session=="
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Cookie") != cookie || len(r.Header.Values("Cookie")) != 1 || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" {
			t.Error("wrong credential transport")
		}
		switch r.URL.Path {
		case "/feed":
			fmt.Fprint(w, `<rss><channel><item><title>Demo</title><size>7</size><enclosure url="/demo.torrent"/></item></channel></rss>`)
		case "/demo.torrent":
			fmt.Fprint(w, "d4:info"+movieInfo+"e")
		case "/redirect":
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		case "/expired":
			http.Error(w, cookie, http.StatusForbidden)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	s := directRSS(t)
	s.client.Transport = server.Client().Transport
	c := Connection{URL: server.URL + "/feed", RSSCookie: cookie}
	page, err := s.Page(t.Context(), c, "Demo", nil, nil, 5, 0)
	if err != nil || len(page.Items) != 1 {
		t.Fatal("feed failed", err)
	}
	item := page.Items[0]
	hash, err := s.ResolveRSSHash(t.Context(), c, item)
	if err != nil || hash != testInfoHash(movieInfo) {
		t.Fatal("metainfo lookup", err)
	}
	file, err := s.FetchTorrent(t.Context(), c, item.TorrentURL, hash, 7)
	if err != nil || string(file.data) != "d4:info"+movieInfo+"e" {
		t.Fatal("torrent handoff", err)
	}
	for _, raw := range []string{"/redirect", "https://elsewhere.invalid/file.torrent", "http://" + strings.TrimPrefix(server.URL, "https://") + "/demo.torrent", "/demo.torrent?echo=" + url.QueryEscape("fixture+session==")} {
		if _, err = s.FetchTorrent(t.Context(), c, raw, hash, 7); err == nil {
			t.Fatal("accepted unsafe download")
		}
	}
	if _, err = s.FetchTorrent(t.Context(), c, "/expired", hash, 7); err != errCredentials {
		t.Fatal("unexpected credential error")
	}
	if calls.Load() != 5 {
		t.Fatal("wrong request count", calls.Load())
	}
	for _, v := range []string{cookie, "fixture+session==", url.QueryEscape("fixture+session==")} {
		if got := CleanTitle(c, "Movie "+v); got != "[redacted]" {
			t.Fatal("reflected credential in title")
		}
	}
	reflected := strings.Replace(movieInfo, "4:Demo", "17:fixture+session==", 1)
	if _, err := verifyTorrentForSource([]byte("d4:info"+reflected+"e"), testInfoHash(reflected), 7, c); err == nil {
		t.Fatal("passed reflected credential to client")
	}
}

func TestRSSCookieValidation(t *testing.T) {
	for _, raw := range []string{"", "abc", "session=", "sid=a; sid=b", "sid=a; Domain=allowed.test", "sid=a; Path=/", "sid=a; Secure", "Cookie: sid=a", "sid=a\r\nNew: header", strings.Repeat("x", 4096) + "=xx"} {
		if ValidRSSCookie(raw) {
			t.Error("accepted invalid cookie")
		}
	}
	if !ValidRSSCookie("uid=27; session=fixture+session==") {
		t.Fatal("valid cookie rejected")
	}
}
