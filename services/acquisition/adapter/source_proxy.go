package adapter

import (
	"errors"
	"net/http"
	"net/url"
	"os"
)

// Only source adapters use this client. Do not consult NO_PROXY or fall back
// to direct requests when an explicit proxy is invalid or unavailable.
func sourceClient() *http.Client {
	c := newClient()
	raw := os.Getenv("CASK_SOURCE_PROXY")
	if raw == "" {
		return c
	}
	proxy, err := url.Parse(raw)
	c.Transport.(*http.Transport).Proxy = func(*http.Request) (*url.URL, error) {
		if err != nil || proxy.Hostname() == "" || (proxy.Scheme != "http" && proxy.Scheme != "https" && proxy.Scheme != "socks5" && proxy.Scheme != "socks5h") || proxy.RawQuery != "" || proxy.Fragment != "" || proxy.Path != "" && proxy.Path != "/" {
			return nil, errors.New("invalid source proxy configuration")
		}
		return proxy, nil
	}
	return c
}
