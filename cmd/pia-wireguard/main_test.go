package main

import (
	"crypto/ecdh"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stub func(*http.Request) (*http.Response, error)

func (f stub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(code int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func TestPIA(t *testing.T) {
	const list = `{"regions":[{"id":"nl","name":"Netherlands","servers":{"wg":[{"ip":"10.0.0.10","cn":"private"},{"ip":"198.51.100.10","cn":"nl-1"},{"ip":"198.51.100.11","cn":"nl-2"}]}}]}` + "\nsignature"
	api := stub(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case serversURL:
			return reply(200, list)
		case tokenURL:
			if r.Method != "POST" || r.FormValue("username") != "user" || r.FormValue("password") != "test secret" {
				t.Fatal("wrong login")
			}
			return reply(200, `{"token":"ticket+/="}`)
		}
		t.Fatal("unexpected destination")
		return nil, nil
	})
	var pub string
	connect := func(s server) http.RoundTripper {
		transport := gateway(s).(*http.Transport)
		cfg := transport.TLSClientConfig
		if cfg.ServerName != s.CN || cfg.InsecureSkipVerify || cfg.MinVersion < tls.VersionTLS12 || len(cfg.RootCAs.Subjects()) != 1 {
			t.Fatal("provider trust")
		}
		return stub(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != s.CN+":1337" || r.URL.Path != "/addKey" || r.URL.Query().Get("pt") != "ticket+/=" {
				t.Fatal("wrong registration")
			}
			pub = r.URL.Query().Get("pubkey")
			if s.CN == "nl-1" {
				return reply(503, "unavailable")
			}
			return reply(200, fmt.Sprintf(`{"status":"OK","server_key":%q,"peer_ip":"10.24.8.3","server_port":1337}`, pub))
		})
	}
	data, err := provision(t.Context(), "user", "test secret", "NETHERLANDS", api, connect)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if save(dir, data) != nil {
		t.Fatal("save")
	}
	path := filepath.Join(dir, "wg0.conf")
	content, err := os.ReadFile(path)
	info, e := os.Stat(path)
	conf := string(content)
	if err != nil || e != nil || info.Mode().Perm() != 0600 || !strings.Contains(conf, "Address = 10.24.8.3/32") || !strings.Contains(conf, "Endpoint = 198.51.100.11:1337") || strings.Contains(conf, "test secret") || strings.Contains(conf, "ticket") {
		t.Fatal("profile")
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(strings.Split(conf, "\n")[1], "PrivateKey = "))
	key, e := ecdh.X25519().NewPrivateKey(raw)
	if e != nil || base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()) != pub {
		t.Fatal("wrong public key registered")
	}
	if _, e := provision(t.Context(), "user", "test secret", "wrong", api, connect); e == nil || failureStage(e) != "region" {
		t.Fatal("region fallback")
	}
	if _, e := provision(t.Context(), "user", "test secret", "nl", stub(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == serversURL {
			return reply(200, list)
		}
		res, _ := reply(302, "test secret")
		res.Header.Set("Location", "https://untrusted.invalid")
		return res, nil
	}), connect); e == nil || failureStage(e) != "login" || strings.Contains(e.Error(), "secret") {
		t.Fatal("redirect or leaked credentials")
	}
}
