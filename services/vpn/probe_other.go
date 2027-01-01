//go:build !linux

package vpn

import (
	"context"
	"net"
	"os/exec"
)

func boundDial(context.Context, string, string) (net.Conn, error) { return nil, unavailable }
func provisionPIA(context.Context, *exec.Cmd) error               { return unavailable }
func blockedByFirewall(context.Context, error) bool               { return false }
