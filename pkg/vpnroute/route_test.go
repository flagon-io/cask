package vpnroute

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestControl(t *testing.T) {
	token := strings.Repeat("x", 32)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing authentication")
		}
		switch r.URL.Path {
		case "/v1/routes/feeds":
			w.Write([]byte("vpn"))
		case "/v1/routes/sources":
			http.Redirect(w, r, "/v1/routes/feeds", 302)
		case "/v1/routes/metadata":
			w.Write([]byte("direct extra"))
		default:
			w.WriteHeader(503)
			w.Write([]byte("direct"))
		}
	}))
	defer h.Close()
	for _, scope := range []string{"feeds", "sources", "metadata", "torrents"} {
		mode, err := route(t.Context(), client(), h.URL, scope, token)
		if scope == "feeds" {
			if mode != "vpn" || err != nil {
				t.Fatal("valid lease")
			}
		} else if err == nil || mode != "" {
			t.Fatal("untrusted lease", scope)
		}
	}
}

func TestTransport(t *testing.T) {
	t.Setenv("CASK_VPN_MANAGED", "")
	if Transport("sources", nil) != nil {
		t.Fatal("changed unmanaged transport")
	}
	t.Setenv("CASK_VPN_MANAGED", "true")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer s.Close()
	for _, tc := range []struct{ scope, mode, host, want string }{
		{"sources", "vpn", "example.com", "vpn:8888"},
		{"feeds", "vpn", "example.com", "vpn:8888"},
		{"metadata", "direct", "example.com", "example.com:80"},
		{"torrents", "vpn", "torrent:8091", "vpn:8091"},
		{"torrents", "direct", "torrent:8091", "torrent:8091"},
		{"torrents", "direct", "example.com", ""},
		{"feeds", "paused", "example.com", ""},
	} {
		dialed := make(chan string, 2)
		original := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialed <- address
			return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
		}}
		tr := Transport(tc.scope, original).(*transport)
		tr.decide = func(_ context.Context, scope string) (string, error) {
			if scope != tc.scope {
				t.Fatal("wrong scope")
			}
			return tc.mode, nil
		}
		req, _ := http.NewRequest("GET", "http://"+tc.host+"/", nil)
		res, err := tr.RoundTrip(req)
		if res != nil {
			res.Body.Close()
		}
		if (err == nil) != (tc.want != "") || req.URL.Host != tc.host {
			t.Fatal(tc.scope, tc.mode, err)
		}
		if tc.want == "" {
			if len(dialed) != 0 {
				t.Fatal("unexpected connection")
			}
		} else if len(dialed) != 1 || <-dialed != tc.want {
			t.Fatal("wrong target", tc.scope)
		}
	}
}
