package acquisition

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const maxBodyBytes = 8 << 20

var errUpstream = errors.New("Upstream connection failed or returned invalid data")
var errCredentials = errors.New("Upstream credentials were rejected")

func newClient() *http.Client {
	return &http.Client{Timeout: sourceTimeout, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext, MaxIdleConns: 24, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 4 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func endpoint(c savedConnection, path ...string) *url.URL {
	u, _ := url.Parse(c.URL)
	if len(path) > 0 {
		return u.JoinPath(path...)
	}
	return u
}
func (s *Service) read(req *http.Request) ([]byte, *http.Response, error) {
	res, err := s.client.Do(req)
	if err != nil {
		return nil, nil, errUpstream
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, res, errCredentials
	}
	if res.StatusCode != 200 {
		return nil, res, fmt.Errorf("Upstream returned HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes {
		return nil, res, errUpstream
	}
	return data, res, nil
}
func opaqueID(source, identity string) string {
	sum := sha256.Sum256([]byte(source + "\x00" + identity))
	return hex.EncodeToString(sum[:])
}
func cleanTitle(c savedConnection, v string) string {
	// Redact known credentials and bound untrusted title metadata. The UI
	// renders plain text; provider links and paths are not mapped into results.
	if c.Secret != "" {
		for _, secret := range []string{c.Secret, url.QueryEscape(c.Secret), url.PathEscape(c.Secret)} {
			v = strings.ReplaceAll(v, secret, "[redacted]")
		}
	}
	v = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, v)
	v = strings.TrimSpace(v)
	r := []rune(v)
	if len(r) > 300 {
		v = string(r[:300])
	}
	return v
}
func protocol(c savedConnection) string {
	if c.Kind == "newznab" || c.Kind == "sabnzbd" {
		return "usenet"
	}
	return "torrent"
}
