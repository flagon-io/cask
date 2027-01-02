package vpnroute

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Reuse one transport throughout a loss and recovery. Every request needs
// a fresh decision and a missing proxy never authorizes a direct retry.
func TestProtectedRouteRecovery(t *testing.T) {
	t.Setenv("CASK_VPN_MANAGED", "true")
	token := strings.Repeat("x", 32)
	var healthy, reachable atomic.Bool
	var decisions, connections atomic.Int32
	ctl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("control token")
		}
		decisions.Add(1)
		if !healthy.Load() {
			w.WriteHeader(503)
			return
		}
		io.WriteString(w, "vpn")
	}))
	defer ctl.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("gateway token went to data path")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxy.Close()
	control := client()
	defer control.CloseIdleConnections()
	for _, scope := range []string{"torrents", "sources", "feeds", "metadata"} {
		host, want := "source.invalid", "vpn:8888"
		if scope == "torrents" {
			host, want = "torrent:8091", "vpn:8091"
		}
		original := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			connections.Add(1)
			if address != want {
				t.Errorf("%s: unexpected route %s", scope, address)
				return nil, blocked
			}
			if !reachable.Load() {
				return nil, blocked
			}
			return (&net.Dialer{}).DialContext(ctx, network, proxy.Listener.Addr().String())
		}}
		tr := Transport(scope, original).(*transport)
		tr.decide = func(ctx context.Context, s string) (string, error) {
			if s != scope {
				t.Fatal("scope changed")
			}
			return route(ctx, control, ctl.URL, s, token)
		}
		for _, state := range []struct{ lease, proxy bool }{{true, true}, {false, true}, {true, false}, {false, false}, {true, true}} {
			healthy.Store(state.lease)
			reachable.Store(state.proxy)
			decisions.Store(0)
			connections.Store(0)
			req, _ := http.NewRequestWithContext(t.Context(), "GET", "http://"+host+"/", nil)
			resp, err := tr.RoundTrip(req)
			if resp != nil {
				resp.Body.Close()
			}
			if (err == nil) != (state.lease && state.proxy) || decisions.Load() != 1 || (connections.Load() != 0) != state.lease {
				t.Errorf("%s lease=%t proxy=%t decisions=%d connections=%d err=%v", scope, state.lease, state.proxy, decisions.Load(), connections.Load(), err)
			}
		}
	}
}
