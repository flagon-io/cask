// Package vpnroute asks the managed gateway for each outgoing route.
// Unmanaged installations retain their original transports.
package vpnroute

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
)

const Gateway = "http://vpn:8094"

var blocked = errors.New("VPN route unavailable")

func Managed() bool { return os.Getenv("CASK_VPN_MANAGED") != "" }
func client() *http.Client {
	return &http.Client{Timeout: time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

var control = client()

func Route(ctx context.Context, scope string) (string, error) {
	base := Gateway
	if os.Getenv("CASK_PEER_MODE") == "vpn" {
		base = "http://127.0.0.1:8094"
	}
	return route(ctx, control, base, scope, os.Getenv("CASK_VPN_TOKEN"))
}
func route(ctx context.Context, c *http.Client, base, scope, token string) (string, error) {
	if len(token) < 32 {
		return "", blocked
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/v1/routes/"+scope, nil)
	if err != nil {
		return "", blocked
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.Do(req)
	if err != nil {
		return "", blocked
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16))
	value := string(data)
	if err != nil || res.StatusCode != 200 || value != "vpn" && value != "direct" {
		return "", blocked
	}
	return value, nil
}
func Transport(scope string, original http.RoundTripper) http.RoundTripper {
	if !Managed() {
		return original
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if custom, ok := original.(*http.Transport); ok {
		tr = custom.Clone()
	}
	if scope == "torrents" {
		tr.ResponseHeaderTimeout = 35 * time.Second
	}
	// Do not reuse an established proxy connection after a policy change.
	tr.DisableKeepAlives = true
	tr.Proxy = nil
	return &transport{scope: scope, direct: tr, proxy: tr.Clone(), decide: Route}
}

type transport struct {
	scope         string
	direct, proxy *http.Transport
	decide        func(context.Context, string) (string, error)
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	mode, err := t.decide(req.Context(), t.scope)
	if err != nil || mode != "vpn" && mode != "direct" {
		return nil, blocked
	}
	if t.scope == "torrents" {
		if req.URL.Scheme != "http" || req.URL.Host != "torrent:8091" || req.URL.User != nil {
			return nil, blocked
		}
		if mode == "vpn" {
			req = req.Clone(req.Context())
			req.URL.Host = "vpn:8091"
			req.Host = req.URL.Host
		}
		return t.direct.RoundTrip(req)
	}
	if mode == "direct" {
		return t.direct.RoundTrip(req)
	}
	proxy := t.proxy.Clone()
	proxy.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: "vpn:8888"})
	return proxy.RoundTrip(req)
}
