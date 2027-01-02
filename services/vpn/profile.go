package vpn

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

func validKey(v string) bool {
	b, err := base64.StdEncoding.Strict().DecodeString(v)
	return err == nil && len(b) == 32 && len(v) == 44 && v != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
}
func validAddress(v string) bool {
	a, err := netip.ParsePrefix(v)
	return err == nil && a.Addr().Is4() && a.Addr().IsGlobalUnicast()
}

var hostName = regexp.MustCompile(`^[a-zA-Z0-9][A-Za-z0-9.-]{0,251}[A-Za-z0-9]$`)

func validHost(v string) bool {
	addr, err := netip.ParseAddr(v)
	if err == nil {
		return addr.Is4() && addr.IsGlobalUnicast() && !addr.IsPrivate()
	}
	return strings.Contains(v, ".") && hostName.MatchString(v)
}
func validPort(v string) bool { n, e := strconv.ParseUint(v, 10, 16); return e == nil && n > 0 }

// Parse only the fields used by Gluetun. Never execute wg-quick hooks or
// let a profile override routing, firewall, DNS or local filesystem settings.
func wireGuard(raw string) (map[string]string, error) {
	section := ""
	fields := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.EqualFold(line, "[Interface]") && section == "" {
			section = "interface"
			continue
		}
		if strings.EqualFold(line, "[Peer]") && section == "interface" {
			section = "peer"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if !ok || v == "" || fields[k] != "" {
			return nil, errors.New("Use a single WireGuard interface and one peer with no duplicate settings.")
		}
		switch section + "." + k {
		case "interface.privatekey", "interface.address", "interface.mtu", "interface.dns", "peer.publickey", "peer.endpoint", "peer.allowedips", "peer.presharedkey", "peer.persistentkeepalive":
			fields[k] = v
		default:
			return nil, errors.New("Unsupported WireGuard setting. Remove scripts, custom routes and additional peers.")
		}
	}
	addr := ""
	for _, a := range strings.Split(fields["address"], ",") {
		a = strings.TrimSpace(a)
		if validAddress(a) {
			addr = a
			break
		}
	}
	host, port, err := net.SplitHostPort(fields["endpoint"])
	if err != nil || !validHost(host) || !validPort(port) {
		return nil, errors.New("Provide a public WireGuard endpoint and port.")
	}
	if !validKey(fields["privatekey"]) || !validKey(fields["publickey"]) || fields["presharedkey"] != "" && !validKey(fields["presharedkey"]) {
		return nil, errors.New("Check the WireGuard private, public and optional preshared keys.")
	}
	if addr == "" || !strings.Contains(","+strings.ReplaceAll(fields["allowedips"], " ", "")+",", ",0.0.0.0/0,") {
		return nil, errors.New("Use an IPv4 tunnel address and include 0.0.0.0/0 in AllowedIPs.")
	}
	env := map[string]string{"WIREGUARD_PRIVATE_KEY": fields["privatekey"], "WIREGUARD_PUBLIC_KEY": fields["publickey"], "WIREGUARD_PRESHARED_KEY": fields["presharedkey"], "WIREGUARD_ENDPOINT_IP": host, "WIREGUARD_ENDPOINT_PORT": port, "WIREGUARD_ADDRESSES": addr, "WIREGUARD_ALLOWED_IPS": "0.0.0.0/0"}
	if s := fields["mtu"]; s != "" {
		n, e := strconv.Atoi(s)
		if e != nil || n < 576 || n > 9000 {
			return nil, errors.New("Invalid tunnel MTU.")
		}
		env["WIREGUARD_MTU"] = strconv.Itoa(n)
	}
	if s := fields["persistentkeepalive"]; s != "" {
		n, e := strconv.ParseUint(s, 10, 16)
		if e != nil {
			return nil, errors.New("Invalid keepalive.")
		}
		env["WIREGUARD_PERSISTENT_KEEPALIVE_INTERVAL"] = fmt.Sprintf("%ds", n)
	}
	return env, nil
}

var safeOption = regexp.MustCompile(`^[A-Za-z0-9._:+@/=-]+$`)
var pemLine = regexp.MustCompile(`^([A-Za-z0-9+/=]+|-----[A-Za-z0-9 -]+-----)$`)

// Rebuild a single-remote client profile from a positive list. No includes,
// plugins, hooks, credential file references or management interfaces.
func openVPN(raw string) (string, error) {
	var lines []string
	block := ""
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if block != "" {
			if line == "</"+block+">" {
				block = ""
			} else if !pemLine.MatchString(line) {
				return "", errors.New("Invalid inline OpenVPN certificate or key.")
			}
			lines = append(lines, line)
			continue
		}
		switch line {
		case "<ca>", "<cert>", "<key>", "<tls-auth>", "<tls-crypt>":
			block = strings.Trim(line, "<>")
			if seen[block] {
				return "", errors.New("Duplicate OpenVPN certificate or key.")
			}
			seen[block] = true
			lines = append(lines, line)
			continue
		}
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue
		}
		for _, s := range parts {
			if !safeOption.MatchString(s) {
				return "", errors.New("Remove quoted values and inline comments from OpenVPN settings.")
			}
		}
		k := parts[0]
		line = strings.Join(parts, " ")
		switch k {
		case "remote":
			if len(parts) == 4 && parts[3] != "udp" && parts[3] != "tcp" && parts[3] != "tcp-client" {
				return "", errors.New("Use TCP or UDP on the OpenVPN remote.")
			}
			if seen[k] || len(parts) < 3 || len(parts) > 4 || !validHost(parts[1]) || !validPort(parts[2]) {
				return "", errors.New("Use one public remote server with a port.")
			}
		case "proto":
			if seen[k] || len(parts) != 2 || parts[1] != "tcp" && parts[1] != "tcp-client" && parts[1] != "udp" {
				return "", errors.New("Choose TCP or UDP for OpenVPN.")
			}
		case "remote-cert-tls":
			if line != "remote-cert-tls server" {
				return "", errors.New("Require an OpenVPN server certificate.")
			}
		case "dev":
			if line != "dev tun" && line != "dev tun0" {
				return "", errors.New("Use a tun device.")
			}
		case "auth-user-pass":
			if len(parts) != 1 {
				return "", errors.New("Remove the auth-user-pass filename and use the login fields.")
			}
		case "client", "tls-client", "nobind", "persist-key", "persist-tun", "remote-random", "auth-nocache", "pull", "fast-io", "float", "explicit-exit-notify", "mute-replay-warnings", "disable-occ", "resolv-retry", "connect-retry", "connect-timeout", "reneg-sec", "keepalive", "ping", "ping-restart", "auth", "cipher", "data-ciphers", "data-ciphers-fallback", "tls-version-min", "tls-cipher", "tls-ciphersuites", "key-direction", "tun-mtu", "mssfix", "sndbuf", "rcvbuf", "verify-x509-name", "verb":
		default:
			return "", errors.New("Unsupported OpenVPN directive. Use a standalone client profile with inline certificates and no scripts or file paths.")
		}
		seen[k] = true
		lines = append(lines, strings.Join(parts, " "))
	}
	if block != "" || !seen["ca"] || !seen["client"] || !seen["remote"] || !seen["remote-cert-tls"] || !seen["dev"] || !seen["proto"] {
		return "", errors.New("Include client, dev tun, proto, one remote, remote-cert-tls server and an inline CA.")
	}
	return strings.Join(lines, "\n") + "\n", nil
}
