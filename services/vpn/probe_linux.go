package vpn

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

func boundDial(ctx context.Context, device, address string) (net.Conn, error) {
	d := net.Dialer{Control: func(_, _ string, raw syscall.RawConn) error {
		var e error
		if err := raw.Control(func(fd uintptr) { e = unix.BindToDevice(int(fd), device) }); err != nil {
			return err
		}
		if e != nil {
			return unavailable
		}
		return nil
	}}
	return d.DialContext(ctx, "tcp4", address)
}

// Gluetun intentionally leaves OUTPUT closed after a stop. During fresh
// PIA registration only the privileged helper's marked TLS sockets may
// reach the login endpoints and registration port. The unprivileged peer
// has neither NET_ADMIN nor NET_RAW. Remove the rule before tunnel startup.
func provisionPIA(ctx context.Context, cmd *exec.Cmd) error {
	fw := dropPolicy(ctx)
	if fw == "" {
		return cmd.Run()
	}
	rule := []string{"OUTPUT", "-o", "eth0", "-p", "tcp", "-m", "multiport", "--dports", "443,1337", "-m", "mark", "--mark", "0x4341534b", "-j", "ACCEPT"}
	if exec.CommandContext(ctx, fw, append([]string{"-I"}, rule...)...).Run() != nil {
		return unavailable
	}
	err := cmd.Run()
	cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if exec.CommandContext(cleanup, fw, append([]string{"-D"}, rule...)...).Run() != nil {
		return unavailable
	}
	return err
}

func blockedByFirewall(ctx context.Context, err error) bool {
	var n net.Error
	if !errors.Is(err, unix.EPERM) && !errors.Is(err, unix.EACCES) && !(errors.As(err, &n) && n.Timeout()) {
		return false
	}
	return dropPolicy(ctx) != ""
}

func dropPolicy(ctx context.Context) string {
	for _, cmd := range []string{"iptables", "iptables-nft", "iptables-legacy"} {
		if out, e := exec.CommandContext(ctx, cmd, "-S", "OUTPUT").Output(); e == nil && strings.HasPrefix(string(out), "-P OUTPUT DROP") {
			return cmd
		}
	}
	return ""
}
