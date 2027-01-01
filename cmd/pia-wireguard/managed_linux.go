package main

import (
	"context"
	"net"
	"os"
	"syscall"
)

// Only the managed gateway builds this file into its registration helper.
// Match the temporary TLS rule in services/vpn/probe_linux.go. Docker DNS
// remains available even if Gluetun previously replaced resolv.conf.
func init() {
	if os.Getenv("CASK_MANAGED_PIA") != "true" {
		return
	}
	bootstrap.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.11:53")
	}}
	bootstrap.Control = func(_, _ string, raw syscall.RawConn) error {
		var err error
		if e := raw.Control(func(fd uintptr) {
			err = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_MARK, 0x4341534b)
		}); e != nil {
			return e
		}
		return err
	}
}
