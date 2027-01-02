package vpn

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/vpn/contract"
)

const configPath = "/profile/custom.ovpn"

var unavailable = errors.New("gateway unavailable")

// Gluetun can replace resolv.conf with its own loopback server. Before
// tunnel startup, resolve only the chosen endpoint via Compose DNS.
var bootstrapDNS = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.11:53")
}}

func endpointIP(ctx context.Context, host string) (string, error) {
	if net.ParseIP(host) != nil && validHost(host) {
		return host, nil
	}
	ips, err := bootstrapDNS.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 || !validHost(ips[0].String()) {
		return "", setupFailure("Cannot resolve a public IPv4 address for the VPN endpoint. Check the profile hostname and gateway DNS.")
	}
	return ips[0].String(), nil
}

func configuration(ctx context.Context, in contract.VPNSave) (map[string]string, error) {
	env := map[string]string{
		"VPN_SERVICE_PROVIDER": in.Provider, "VPN_TYPE": in.Protocol, "SERVER_COUNTRIES": in.Country, "SERVER_REGIONS": in.Region, "SERVER_HOSTNAMES": in.Server,
		// The pinned release dereferences these rates even with profiling off.
		"PPROF_ENABLED": "no", "PPROF_BLOCK_PROFILE_RATE": "0", "PPROF_MUTEX_PROFILE_RATE": "0", "PPROF_HTTP_SERVER_ADDRESS": "127.0.0.1:6060",
		"PUBLICIP_ENABLED": "off", "VERSION_INFORMATION": "off",
		"FIREWALL": "on", "FIREWALL_INPUT_PORTS": "8094,8091,8888",
		"HTTPPROXY": "on", "HTTPPROXY_LOG": "off",
		"HTTP_CONTROL_SERVER_ADDRESS": "127.0.0.1:8000",
		"HEALTH_RESTART_VPN":          "on", "VPN_INTERFACE": "tun0", "LOG_LEVEL": "error",
	}
	if in.Protocol == "openvpn" {
		env["OPENVPN_USER"] = in.Username
		env["OPENVPN_PASSWORD"] = in.Password
		if in.Provider == "custom" {
			lines := strings.Split(in.Profile, "\n")
			for i, line := range lines {
				if strings.HasPrefix(line, "remote ") {
					args := strings.Fields(line)
					host, err := endpointIP(ctx, args[1])
					if err != nil {
						return nil, err
					}
					args[1] = host
					lines[i] = strings.Join(args, " ")
				}
			}
			if store(configPath, []byte(strings.Join(lines, "\n"))) != nil {
				return nil, unavailable
			}
			env["OPENVPN_CUSTOM_CONFIG"] = configPath
		}
		return env, nil
	}
	if in.Provider != "pia" && in.Provider != "custom" {
		env["WIREGUARD_PRIVATE_KEY"] = in.PrivateKey
		env["WIREGUARD_PRESHARED_KEY"] = in.PresharedKey
		if in.Address != "" {
			env["WIREGUARD_ADDRESSES"] = in.Address
		}
		return env, nil
	}
	profile := in.Profile
	if in.Provider == "pia" {
		cmd := exec.CommandContext(ctx, "/pia-wireguard")
		cmd.Env = []string{"CASK_MANAGED_PIA=true", "VPN_SERVICE_PROVIDER=pia", "VPN_TYPE=wireguard", "PIA_USER=" + in.Username, "PIA_PASS=" + in.Password, "SERVER_REGIONS=" + in.Region}
		var stage bytes.Buffer
		cmd.Stdout = &stage
		if provisionPIA(ctx, cmd) != nil {
			return nil, piaFailure(stage.String())
		}
		data, err := os.ReadFile("/profile/wg0.conf")
		_ = os.Remove("/profile/wg0.conf")
		if err != nil {
			return nil, unavailable
		}
		profile = string(data)
		env["SERVER_REGIONS"] = ""
		env["VPN_SERVICE_PROVIDER"] = "custom"
	}
	wg, err := wireGuard(profile)
	if err != nil {
		return nil, err
	}
	host, err := endpointIP(ctx, wg["WIREGUARD_ENDPOINT_IP"])
	if err != nil {
		return nil, err
	}
	wg["WIREGUARD_ENDPOINT_IP"] = host
	for key, value := range wg {
		env[key] = value
	}
	return env, nil
}

type setupFailure string

func (e setupFailure) Error() string { return string(e) }

func piaFailure(stage string) error {
	switch stage {
	case "directory":
		return setupFailure("Cannot reach the PIA region directory. Check gateway DNS and outbound HTTPS.")
	case "region":
		return setupFailure("PIA has no WireGuard server for this region. Check the region name or ID.")
	case "login":
		return setupFailure("Could not sign in to PIA. Check your account credentials and HTTPS connection.")
	case "registration":
		return setupFailure("PIA WireGuard registration failed. Check outbound TCP port 1337 or choose another region.")
	default:
		return unavailable
	}
}

func setupMessage(err error) string {
	msg := "Cannot prepare VPN. Check profile, region and credentials."
	if failure, ok := err.(setupFailure); ok {
		msg = failure.Error()
	}
	return msg + " Protected routes are blocked. Retrying automatically."
}

type process struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func launch(ctx context.Context, in contract.VPNSave) (*process, error) {
	prep, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	vars, err := configuration(prep, in)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command("/gluetun-entrypoint")
	// Never pass the gateway control credential or inherited VPN overrides.
	cmd.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root"}
	for key, value := range vars {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	return p, nil
}
func (p *process) stop() {
	// Stop granting leases before the gateway can remove its firewall.
	time.Sleep(4 * time.Second)
	_ = p.cmd.Process.Signal(os.Interrupt)
	select {
	case <-p.done:
	case <-time.After(8 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
	_ = os.Remove(configPath)
}

func health(ctx context.Context) bool {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:9999/", nil)
	c := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// Confirm an exit address over TLS on the tunnel itself. For an explicit
// firewall check, try TCP on the same reachable destination via eth0 only.
// Never send application data on that interface.
func verify(ctx context.Context, test bool) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	if !health(ctx) {
		return "", ""
	}
	var destination string
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return boundDial(ctx, "tun0", addr)
	}}
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { destination = info.Conn.RemoteAddr().String() }}
	req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", "https://api.ipify.org/", nil)
	res, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 65))
	ip, parse := netip.ParseAddr(strings.TrimSpace(string(body)))
	if err != nil || parse != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() || res.StatusCode != 200 {
		return "", ""
	}
	if !test {
		return ip.String(), ""
	}
	if _, err := net.InterfaceByName("eth0"); err != nil || destination == "" {
		return "", "inconclusive"
	}
	direct, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := boundDial(direct, "eth0", destination)
	if err == nil {
		conn.Close()
		return "", "exposed"
	}
	if ctx.Err() != nil || !blockedByFirewall(ctx, err) || !health(ctx) {
		return "", "inconclusive"
	}
	return ip.String(), "blocked"
}

func (s *Service) publish(epoch uint64, state, ip, kill, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if epoch != s.epoch || s.status.State == "testing" && kill == "" && state == "connected" {
		return
	}
	s.status.State = state
	s.status.ExitIP = ip
	s.status.Message = message
	if kill != "" {
		s.status.KillSwitch = kill
	}
	s.status.Checked = time.Now().UTC().Format(time.RFC3339)
	if state == "connected" {
		s.healthyUntil = time.Now().Add(16 * time.Second)
	} else {
		s.healthyUntil = time.Time{}
	}
}

// Gluetun can still report healthy when the return path is broken. An
// incoming packet or a local health response cannot prove round-trip access.
// Bound the interval between tunnel-bound HTTPS checks for protected routes.
func exitInterval(routes contract.VPNRoutes) time.Duration {
	if routes.Torrents == "vpn" || routes.Sources || routes.Feeds || routes.Metadata {
		return 24 * time.Second
	}
	return 2 * time.Minute
}

func (s *Service) Run(ctx context.Context) {
	var p *process
	var epoch uint64
	var retry, verified time.Time
	var ip string
	failures := 0
	defer func() {
		if p != nil {
			p.stop()
		}
	}()
	for ctx.Err() == nil {
		s.mu.Lock()
		current, gen, test := s.saved, s.epoch, s.status.State == "testing"
		s.mu.Unlock()
		if gen != epoch {
			if p != nil {
				p.stop()
				p = nil
			}
			epoch = gen
			retry = time.Time{}
			verified = time.Time{}
			failures = 0
			continue
		}
		if current.Revision > 0 && p == nil && !time.Now().Before(retry) {
			s.publish(epoch, "connecting", "", "", "Starting VPN and checking network protection.")
			var err error
			p, err = launch(ctx, current)
			if err != nil {
				s.publish(epoch, "blocked", "", "", setupMessage(err))
				retry = time.Now().Add(60*time.Second + time.Duration(rand.IntN(10))*time.Second)
			}
		}
		if p != nil {
			select {
			case <-p.done:
				s.publish(epoch, "blocked", "", "", "Gateway stopped. Check provider settings. Retrying automatically.")
				p = nil
				retry = time.Now().Add(30*time.Second + time.Duration(rand.IntN(10))*time.Second)
				verified = time.Time{}
			default:
				kill := ""
				if test || time.Since(verified) >= exitInterval(current.Routes) {
					ip, kill = verify(ctx, test || verified.IsZero())
					if ip != "" {
						verified = time.Now()
					}
				} else if !health(ctx) {
					ip = ""
				}
				if ip == "" {
					failures++
					verified = time.Time{}
					msg := "Tunnel or exit verification unavailable. Protected routes are blocked. Retrying automatically."
					if kill == "exposed" {
						msg = "Direct connection succeeded. Protected routes are blocked."
					}
					s.publish(epoch, "blocked", "", kill, msg)
					if failures >= 24 {
						p.stop()
						p = nil
						failures = 0
						retry = time.Now().Add(5 * time.Second)
					}
				} else {
					failures = 0
					s.publish(epoch, "connected", ip, kill, "")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-time.After(3 * time.Second):
		}
	}
}
