package vpn

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/vpn/contract"
)

var key = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
var wgProfile = "[Interface]\nAddress=10.0.0.2/32,fc00::1/128\nPrivateKey=" + key + "\nDNS=10.0.0.1\n[Peer]\nPublicKey=" + key + "\nEndpoint=198.51.100.7:51820\nAllowedIPs=0.0.0.0/0, ::/0\nPersistentKeepalive=25\n"

const ovpn = "client\ndev tun\nproto udp\nremote example.com 1194\nremote-cert-tls server\n<ca>\n-----BEGIN CERTIFICATE-----\nY2E=\n-----END CERTIFICATE-----\n</ca>\nauth-user-pass\n"

func TestProtectedRoutesRecheckExit(t *testing.T) {
	for _, r := range []contract.VPNRoutes{{Torrents: "vpn"}, {Sources: true}, {Feeds: true}, {Metadata: true}} {
		if exitInterval(r) != 24*time.Second {
			t.Errorf("missing round-trip checks for %+v", r)
		}
	}
	if exitInterval(contract.VPNRoutes{Torrents: "direct"}) != 2*time.Minute {
		t.Fatal("direct routes should retain the original interval")
	}
}

func custom() contract.VPNSave {
	return contract.VPNSave{Settings: contract.Settings{Provider: "custom", Protocol: "wireguard", Routes: contract.VPNRoutes{Torrents: "vpn", Sources: true, Metadata: true}}, Replace: true, Profile: wgProfile}
}

func TestProfiles(t *testing.T) {
	in, err := prepare(contract.VPNSave{}, custom())
	if err != nil {
		t.Fatal(err)
	}
	env, err := configuration(t.Context(), in)
	if err != nil || env["WIREGUARD_ADDRESSES"] != "10.0.0.2/32" || env["WIREGUARD_ENDPOINT_IP"] != "198.51.100.7" || env["FIREWALL"] != "on" || env["WIREGUARD_PERSISTENT_KEEPALIVE_INTERVAL"] != "25s" || env["WIREGUARD_PRIVATE_KEY"] != key {
		t.Fatal("invalid WireGuard configuration")
	}
	for _, bad := range []string{wgProfile + "PostUp=script", wgProfile + "[Peer]", wgProfile + "PublicKey=" + key, strings.ReplaceAll(wgProfile, key, "secret"), strings.ReplaceAll(wgProfile, "0.0.0.0/0", "10.0.0.0/8"), strings.ReplaceAll(wgProfile, "198.51.100.7", "127.0.0.1")} {
		if _, err := wireGuard(bad); err == nil {
			t.Fatal("unsafe or invalid WireGuard accepted")
		}
	}
	in = custom()
	in.Profile = ovpn
	in.Protocol = "openvpn"
	if _, err := prepare(contract.VPNSave{}, in); err == nil {
		t.Fatal("missing login accepted")
	}
	in.Username = "user"
	in.Password = "pass"
	if _, err := prepare(contract.VPNSave{}, in); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{ovpn + "up script", ovpn + "config other", ovpn + "auth-user-pass /secret", ovpn + "remote 198.51.100.6 1194", ovpn + "plugin /tmp/example", strings.Replace(ovpn, "remote-cert-tls server", "", 1), strings.Replace(ovpn, "<ca>", "", 1)} {
		if _, err := openVPN(bad); err == nil {
			t.Fatal("unsafe or invalid OpenVPN accepted")
		}
	}
}

func TestVPNSetup(t *testing.T) {
	for _, provider := range []string{"PiA", "PrivateInternetAccess", "PRIVATE INTERNET ACCESS"} {
		in := contract.VPNSave{Settings: contract.Settings{Provider: provider, Protocol: " WireGuard ", Region: " Netherlands ", Routes: contract.VPNRoutes{Torrents: "vpn"}}, Replace: true, Username: "user", Password: "fixture"}
		got, err := prepare(contract.VPNSave{}, in)
		if err != nil || got.Provider != "pia" || got.Region != "Netherlands" || got.Protocol != "wireguard" {
			t.Fatal(provider, err)
		}
	}
	for _, stage := range []string{"directory", "region", "login", "registration", "secret-value"} {
		msg := setupMessage(piaFailure(stage))
		if strings.Contains(msg, "secret-value") || !strings.Contains(msg, "blocked") || (stage != "secret-value") != strings.Contains(msg, "PIA") {
			t.Fatal("unsafe or incorrect status", stage)
		}
	}
	in := custom()
	in.Profile = "\ufeff" + strings.ReplaceAll(in.Profile, "\n", "\r\n")
	if _, err := prepare(contract.VPNSave{}, in); err != nil {
		t.Fatal(err)
	}
	if _, err := openVPN(strings.Replace(ovpn, "dev tun", "dev  tun", 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := openVPN(ovpn + "proto tcp"); err == nil {
		t.Fatal("ambiguous protocol")
	}
}

func TestProviderCredentials(t *testing.T) {
	for _, p := range Providers {
		if p.ID == "custom" {
			continue
		}
		for proto, supported := range map[string]bool{"openvpn": p.OpenVPN, "wireguard": p.WireGuard} {
			in := custom()
			in.Provider = p.ID
			in.Protocol = proto
			in.Profile = ""
			if proto == "openvpn" || p.ID == "pia" {
				in.Username = "user"
				in.Password = "password"
				if p.ID == "pia" {
					in.Provider = "PiA"
					in.Region = "Netherlands"
				}
			} else {
				in.Address = "10.0.0.1/32"
				in.PrivateKey = key
				if p.ID == "airvpn" {
					in.PresharedKey = key
				}
			}
			next, err := prepare(contract.VPNSave{}, in)
			if (err == nil) != supported || next.Provider != p.ID {
				t.Fatalf("%s %s: unexpected support", p.ID, proto)
			}
			if supported && (proto == "openvpn" || p.ID != "pia") {
				env, err := configuration(t.Context(), next)
				if err != nil || env["VPN_SERVICE_PROVIDER"] != p.ID || env["VPN_TYPE"] != proto {
					t.Fatal(p.ID)
				}
			}
		}
	}
}

func TestManagedGateway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("x", 32)
	h := s.Handler(token)
	check := func(method, path string, body any, code int, auth, admin bool) string {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if admin {
			req.Header.Set("X-Cask-Admin", "true")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s status %d want %d", method, path, w.Code, code)
		}
		out := w.Body.String()
		if strings.Contains(out, key) || strings.Contains(out, "[Interface]") {
			t.Fatal("profile leaked")
		}
		return out
	}
	route := func(scope, expected string) {
		t.Helper()
		code := 200
		if expected == "" {
			code = 503
		}
		if check("GET", "/v1/routes/"+scope, nil, code, true, false) != expected {
			t.Fatal(scope)
		}
	}
	const api = "/v1/vpn"
	s.locations = []contract.VPNLocations{{Provider: "pia", Protocol: "wireguard", Regions: []string{"Netherlands"}}}
	check("GET", api+"?locations=true", nil, 403, true, false)
	if !strings.Contains(check("GET", api+"?locations=true", nil, 200, true, true), "Netherlands") || strings.Contains(check("GET", api, nil, 200, true, true), "Netherlands") {
		t.Fatal("directory should only be returned when requested")
	}
	check("GET", api, nil, 401, false, true)
	check("GET", api, nil, 403, true, false)
	check("PUT", api, custom(), 403, true, false)
	check("GET", "/v1/routes/torrents", nil, 401, false, false)
	route("feeds", "")
	check("PUT", api, custom(), 200, true, true)
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("private storage")
	}
	check("GET", api, nil, 200, true, true)
	check("PUT", api, custom(), 412, true, true)
	check("PUT", api, map[string]any{"revision": 1, "provider": "custom", "protocol": "wireguard", "routes": map[string]any{"torrents": "vpn", "metadata": nil}}, 400, true, true)
	route("sources", "")
	route("feeds", "direct")
	route("metadata", "")
	route("torrents", "")
	epoch := s.epoch
	connect := func() { s.publish(epoch, "connected", "203.0.113.1", "blocked", "") }
	connect()
	route("torrents", "vpn")
	route("metadata", "vpn")
	route("sources", "vpn")
	in := contract.VPNSave{Settings: s.saved.Settings}
	in.Routes.Torrents = "direct"
	check("PUT", api, in, 422, true, true)
	in.ConfirmDirect = true
	check("PUT", api, in, 200, true, true)
	route("torrents", "direct")
	route("sources", "vpn")
	if s.epoch != epoch || s.saved.Profile != wgProfile {
		t.Fatal("route change lost profile or restarted gateway")
	}
	in.Revision = 2
	in.Provider = "nordvpn"
	check("PUT", api, in, 422, true, true)
	action := contract.VPNAction{Revision: 2, Action: "test"}
	check("POST", api+"/check", action, 200, true, true)
	route("sources", "")
	connect()
	s.healthyUntil = time.Now().Add(-time.Second)
	route("sources", "")
	route("torrents", "direct")
	check("POST", api+"/check", action, 409, true, true)
	action.Action = "reconnect"
	check("POST", api+"/check", action, 200, true, true)
	connect()
	route("sources", "")
	restored, err := Open(path)
	if err != nil || restored.saved != s.saved || restored.route("sources") != "paused" {
		t.Fatal("restart did not preserve protected routes")
	}
}
