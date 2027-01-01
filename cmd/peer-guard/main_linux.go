// Only one worker may use the engine state. A lost routing lease immediately
// stops the child. The VPN worker also shares Gluetun's firewall namespace.
package main

import (
	"context"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/flagon-io/cask/pkg/server"
	"github.com/flagon-io/cask/pkg/vpnroute"
	"golang.org/x/sys/unix"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "show-token" {
		if syscall.Exec("/torrent", []string{"/torrent", "show-token"}, nil) != nil {
			log.Fatal("Could not read torrent token")
		}
	}
	mode := os.Getenv("CASK_PEER_MODE")
	if mode != "vpn" && mode != "direct" {
		log.Fatal("Invalid peer worker mode")
	}
	f, e := os.OpenFile("/state/peer.lock", os.O_RDWR|os.O_CREATE, 0600)
	if e != nil {
		log.Fatal("Cannot lock private torrent state")
	}
	defer f.Close()
	ctx, cancel := server.Context()
	defer cancel()
	for ctx.Err() == nil {
		if allowed(ctx, mode) && unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
			if allowed(ctx, mode) {
				serve(ctx, mode)
			}
			_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
func allowed(ctx context.Context, mode string) bool {
	route, err := vpnroute.Route(ctx, "torrents")
	return err == nil && route == mode
}
func serve(ctx context.Context, mode string) {
	cmd := exec.Command("/torrent")
	cmd.Env = []string{"CASK_STREAM_CACHE_GIB=" + os.Getenv("CASK_STREAM_CACHE_GIB")}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	if cmd.Start() != nil {
		log.Print("Could not start peer worker")
		return
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	log.Print("Torrent worker started")
	for {
		select {
		case <-done:
			log.Print("Torrent worker exited")
			return
		case <-ctx.Done():
		case <-time.After(time.Second):
			if allowed(ctx, mode) {
				continue
			}
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		log.Print("Torrent worker paused")
		return
	}
}
