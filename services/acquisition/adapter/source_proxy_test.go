package adapter

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSourceProxyIsolation(t *testing.T) {
	var direct, proxied atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { direct.Add(1) }))
	defer origin.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { proxied.Add(1) }))
	defer proxy.Close()
	t.Setenv("NO_PROXY", "*")
	t.Setenv("CASK_SOURCE_PROXY", proxy.URL)
	for _, driver := range Builtins() {
		indexer, ok := driver.(*indexerAdapter)
		if !ok {
			continue
		}
		res, err := indexer.client.Get(origin.URL)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	if proxied.Load() != 3 || direct.Load() != 0 {
		t.Fatal("source bypassed the proxy")
	}
	proxy.Close()
	for _, address := range []string{proxy.URL, "://invalid", " "} {
		t.Setenv("CASK_SOURCE_PROXY", address)
		if res, err := sourceClient().Get(origin.URL); err == nil {
			res.Body.Close()
			t.Fatal("failed open")
		}
	}
	res, err := newClient().Get(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if direct.Load() != 1 {
		t.Fatal("unexpected direct request")
	}
}
