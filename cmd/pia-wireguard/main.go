// Provision a private WireGuard profile for the optional Gluetun gateway.
// No Cask or media mounts.
package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// PIA's published trust anchor for addKey, from pia-foss/manual-connections.
//
//go:embed ca.rsa.4096.crt
var authority []byte

const serversURL = "https://serverlist.piaservers.net/vpninfo/servers/v6"
const tokenURL = "https://www.privateinternetaccess.com/api/client/v2/token"

type server struct{ IP, CN string }
type directory struct {
	Regions []struct {
		ID, Name string
		Servers  struct{ WG []server }
	}
}
type registration struct {
	Status string
	Peer   string `json:"peer_ip"`
	Key    string `json:"server_key"`
	Port   int    `json:"server_port"`
}

func fetch(client *http.Client, req *http.Request, out any) bool {
	if req == nil {
		return false
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	// The directory has a JSON first line followed by a signature.
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(out) == nil
}

var hostname = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9.-]{0,251}[A-Za-z0-9]$")

func (d directory) region(name string) []server {
	var choices []server
	for _, region := range d.Regions {
		if !strings.EqualFold(region.ID, name) && !strings.EqualFold(region.Name, name) {
			continue
		}
		for _, s := range region.Servers.WG {
			addr, err := netip.ParseAddr(s.IP)
			if err == nil && addr.Is4() && addr.IsGlobalUnicast() && !addr.IsPrivate() && hostname.MatchString(s.CN) {
				choices = append(choices, s)
			}
		}
	}
	return choices
}

func profile(s server, private *ecdh.PrivateKey, r registration) ([]byte, error) {
	addr, err := netip.ParseAddr(r.Peer)
	key, e := base64.StdEncoding.DecodeString(r.Key)
	if r.Status != "OK" || err != nil || !addr.Is4() || !addr.IsPrivate() || e != nil || len(key) != 32 || bytes.Equal(key, make([]byte, 32)) || r.Port < 1 || r.Port > 65535 {
		return nil, errors.New("invalid WireGuard response")
	}
	return fmt.Appendf(nil, "[Interface]\nPrivateKey = %s\nAddress = %s/32\n\n[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0\nEndpoint = %s:%d\n",
		base64.StdEncoding.EncodeToString(private.Bytes()), addr, base64.StdEncoding.EncodeToString(key), s.IP, r.Port), nil
}

var bootstrap = net.Dialer{Timeout: 5 * time.Second}

func gateway(s server) http.RoundTripper {
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(authority)
	dial := bootstrap
	return &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: s.CN},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dial.DialContext(ctx, network, net.JoinHostPort(s.IP, "1337"))
		},
	}
}

var (
	errDirectory = errors.New("PIA region list unavailable")
	errRegion    = errors.New("no PIA WireGuard server for selected region")
	errLogin     = errors.New("PIA login failed")
	errRegister  = errors.New("could not register a WireGuard key with PIA")
)

// The managed gateway accepts only these fixed stage codes. Never forward
// provider responses, account details or registration URLs.
func failureStage(err error) string {
	switch err {
	case errDirectory:
		return "directory"
	case errRegion:
		return "region"
	case errLogin:
		return "login"
	case errRegister:
		return "registration"
	}
	return "setup"
}

func provision(ctx context.Context, user, password, region string, transport http.RoundTripper, connect func(server) http.RoundTripper) ([]byte, error) {
	if user == "" || password == "" || region == "" {
		return nil, errors.New("set PIA_USER, PIA_PASS and one SERVER_REGIONS value")
	}
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var d directory
	request, _ := http.NewRequestWithContext(ctx, "GET", serversURL, nil)
	if !fetch(client, request, &d) {
		return nil, errDirectory
	}
	choices := d.region(region)
	if len(choices) == 0 {
		return nil, errRegion
	}
	var form bytes.Buffer
	fields := multipart.NewWriter(&form)
	if fields.WriteField("username", user) != nil || fields.WriteField("password", password) != nil || fields.Close() != nil {
		return nil, errors.New("cannot prepare login")
	}
	request, _ = http.NewRequestWithContext(ctx, "POST", tokenURL, &form)
	request.Header.Set("Content-Type", fields.FormDataContentType())
	var auth struct{ Token string }
	if !fetch(client, request, &auth) || auth.Token == "" || len(auth.Token) > 4096 {
		return nil, errLogin
	}
	private, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, errors.New("cannot initialize WireGuard")
	}
	params := url.Values{"pt": {auth.Token}, "pubkey": {base64.StdEncoding.EncodeToString(private.PublicKey().Bytes())}}
	for i, s := range choices[:min(3, len(choices))] {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(250*time.Millisecond + time.Duration(randByte())*time.Millisecond):
			}
		}
		client.Transport = connect(s)
		request, _ = http.NewRequestWithContext(ctx, "GET", "https://"+s.CN+":1337/addKey?"+params.Encode(), nil)
		var result registration
		if fetch(client, request, &result) {
			if data, err := profile(s, private, result); err == nil {
				return data, nil
			}
		}
	}
	return nil, errRegister
}

func randByte() byte { var n [1]byte; rand.Read(n[:]); return n[0] }

func save(dir string, data []byte) error {
	f, err := os.CreateTemp(dir, ".profile-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "wg0.conf"))
}

func main() {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("VPN_SERVICE_PROVIDER")))
	if (provider != "pia" && provider != "private internet access" && provider != "privateinternetaccess") || !strings.EqualFold(strings.TrimSpace(os.Getenv("VPN_TYPE")), "wireguard") {
		log.Fatal("PIA WireGuard overlay requires VPN_SERVICE_PROVIDER=PIA and VPN_TYPE=wireguard")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	data, err := provision(ctx, os.Getenv("PIA_USER"), os.Getenv("PIA_PASS"), strings.TrimSpace(os.Getenv("SERVER_REGIONS")), &http.Transport{DisableKeepAlives: true, DialContext: bootstrap.DialContext}, gateway)
	if err != nil {
		if os.Getenv("CASK_MANAGED_PIA") == "true" {
			fmt.Print(failureStage(err))
			os.Exit(1)
		}
		log.Fatal(err)
	}
	if save("/profile", data) != nil {
		log.Fatal("cannot save private WireGuard configuration")
	}
	log.Print("PIA WireGuard profile ready")
}
