package adapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

const maxBodyBytes = 8 << 20
const sourceTimeout = 12 * time.Second

// After the last permission and duplicate checks, finish one add and its
// read-only confirmation even if Discovery disconnects during shutdown.
// Keep the original deadline and leave time for Acquisition to save its
// receipt before the server's ten-second graceful shutdown expires.
func submissionContext(parent context.Context) (context.Context, context.CancelFunc) {
	deadline := time.Now().Add(8 * time.Second)
	if d, ok := parent.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if parent.Err() != nil {
		return parent, func() {}
	}
	return context.WithDeadline(context.WithoutCancel(parent), deadline)
}

type httpDriver struct{ client *http.Client }

var errUpstream = errors.New("Upstream connection failed or returned invalid data")
var errCredentials = errors.New("Upstream credentials were rejected")

func newClient() *http.Client {
	return &http.Client{Timeout: sourceTimeout, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext, MaxIdleConns: 24, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 4 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func endpoint(c Connection, path ...string) *url.URL {
	u, _ := url.Parse(c.URL)
	if len(path) > 0 {
		return u.JoinPath(path...)
	}
	return u
}
func (s *httpDriver) read(req *http.Request) ([]byte, *http.Response, error) {
	return s.readStatus(req, http.StatusOK)
}
func (s *httpDriver) readStatus(req *http.Request, allowed ...int) ([]byte, *http.Response, error) {
	res, err := s.client.Do(req)
	if err != nil {
		return nil, nil, errUpstream
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, res, errCredentials
	}
	if !slices.Contains(allowed, res.StatusCode) {
		return nil, res, fmt.Errorf("Upstream returned HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes {
		return nil, res, errUpstream
	}
	return data, res, nil
}
func OpaqueID(source, identity string) string { return contract.ObservationID(source, identity) }
func CleanTitle(c Connection, v string) string {
	// Redact known credentials and bound untrusted title metadata. The UI
	// renders plain text; provider links and paths are not mapped into results.
	if c.Secret != "" {
		for _, secret := range []string{c.Secret, url.QueryEscape(c.Secret), url.PathEscape(c.Secret)} {
			v = strings.ReplaceAll(v, secret, "[redacted]")
		}
	}
	if c.RSSCookie != "" && containsRSSCookie(c.RSSCookie, v) {
		return "[redacted]"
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

// CredentialsRejected identifies an authentication failure without exposing
// the provider response or credentials to the caller.
func CredentialsRejected(err error) bool { return errors.Is(err, errCredentials) }
