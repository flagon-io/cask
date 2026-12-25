package adapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReleaseCredentials(t *testing.T) {
	c := Connection{URL: "https://source.example/prefix/api", Secret: "test+key"}
	for _, raw := range []string{"?t=get&id=abc%2B123", "/prefix/api?id=abc%2B123&t=get"} {
		if got := releaseURL(c, raw); got != c.URL+"?apikey=test%2Bkey&id=abc%2B123&t=get" {
			t.Error(got)
		}
	}
	for _, raw := range []string{
		"?t=get&id=1&apikey=signed%2fvalue", "?t=get&id=1&sig=signed", "?t=search&id=1",
		"?t=get&id=", "?t=get&id=1&id=2", "?t=get&t=get&id=1", "?t=get&id=1&bad=%XX",
		"/other?t=get&id=1", "/prefix/%61pi?t=get&id=1", "/prefix/api/?t=get&id=1",
	} {
		if got := releaseURL(c, raw); got != downloadURL(c, raw) || strings.Contains(got, "test%2Bkey") {
			t.Error(raw, got)
		}
	}
	for _, raw := range []string{"https://other.example/prefix/api?t=get&id=1", "http://source.example/prefix/api?t=get&id=1", "//other.example/prefix/api?t=get&id=1"} {
		if releaseURL(c, raw) != "" {
			t.Error(raw)
		}
	}
	c.Secret = ""
	if releaseURL(c, "?t=get&id=1") != c.URL+"?t=get&id=1" {
		t.Error("anonymous request changed")
	}
}

func TestAuthenticatedReleaseFetch(t *testing.T) {
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" || r.URL.Query().Get("apikey") != "fixture" || r.URL.Query().Get("t") != "get" {
			t.Error("unexpected request")
			w.WriteHeader(403)
			return
		}
		fetches.Add(1)
		switch r.URL.Query().Get("id") {
		case "nzb":
			fmt.Fprint(w, nzbgetDocument)
		case "torrent":
			fmt.Fprint(w, "d4:info"+movieInfo+"e")
		case "redirect":
			http.Redirect(w, r, "/unexpected", http.StatusFound)
		default:
			t.Error("unexpected release")
		}
	}))
	defer server.Close()
	reg, _ := NewRegistry(Builtins()...)
	nzb, _, _ := reg.Get("newznab")
	torrent, _, _ := reg.Get("torznab")
	c := Connection{URL: server.URL + "/api", Secret: "fixture"}
	data, err := nzb.(NZBSource).FetchNZB(t.Context(), c, "?t=get&id=nzb")
	if err != nil || string(data) != nzbgetDocument {
		t.Fatal(err)
	}
	f, err := torrent.(TorrentSource).FetchTorrent(t.Context(), c, "?t=get&id=torrent", testInfoHash(movieInfo), 7)
	if err != nil || f.hash != testInfoHash(movieInfo) {
		t.Fatal(err)
	}
	if _, err = nzb.(NZBSource).FetchNZB(t.Context(), c, "?t=get&id=redirect"); err == nil || strings.Contains(err.Error(), c.Secret) || fetches.Load() != 3 {
		t.Fatal("redirect or credential disclosure")
	}
}
