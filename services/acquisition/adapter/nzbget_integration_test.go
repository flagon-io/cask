//go:build nzbget

package adapter

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Run only inside the isolated Docker test. Never accept a client address
// from the host or point this test at an existing installation.
func TestNZBGetTransfer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	listen := func() net.Listener {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	news := listen()
	defer news.Close()
	payload := bytes.Repeat([]byte("A"), 8192)
	release := make(chan struct{})
	go func() {
		for {
			conn, err := news.Accept()
			if err != nil {
				return
			}
			go serveArticle(ctx, conn, payload, release)
		}
	}()
	root := t.TempDir()
	control := listen()
	addr := control.Addr().String()
	control.Close()
	args := []string{"-n", "-s"}
	for _, opt := range []string{
		"MainDir=" + root, "DestDir=" + root + "/dst", "InterDir=" + root + "/inter",
		"TempDir=" + root + "/tmp", "QueueDir=" + root + "/queue", "NzbDir=" + root + "/nzb",
		"ControlIP=127.0.0.1", fmt.Sprint("ControlPort=", control.Addr().(*net.TCPAddr).Port),
		"ControlUsername=fixture", "ControlPassword=fixture", "SecureControl=no",
		"Server1.Host=127.0.0.1", fmt.Sprint("Server1.Port=", news.Addr().(*net.TCPAddr).Port),
		"Server1.Connections=1", "Server1.JoinGroup=no", "Server1.Encryption=no",
		"Unpack=no", "ParCheck=manual", "DiskSpace=0", "OutputMode=log", "FlushQueue=yes",
	} {
		args = append(args, "-o", opt)
	}
	reg, _ := NewRegistry(Builtins()...)
	raw, _, _ := reg.Get("nzbget")
	client := raw.(*nzbgetAdapter)
	c := Connection{URL: "http://" + addr, Username: "fixture", Secret: "fixture", AllowSubmissions: true}
	start := func() func() {
		cmd := exec.CommandContext(ctx, "nzbget", args...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 50; i++ {
			if _, err := client.jobs(ctx, c, false); err == nil {
				return func() {
					if err := cmd.Process.Signal(os.Interrupt); err != nil {
						t.Fatal(err)
					}
					if err := cmd.Wait(); err != nil {
						t.Fatal(err)
					}
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		cancel()
		cmd.Wait()
		t.Fatal("client unavailable")
		return nil
	}
	stop := start()
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	restart := func() {
		shutdown := stop
		stop = nil
		shutdown()
		stop = start()
	}
	const title = "Fixture.Movie.2024.1080p.WEB"
	data := []byte(fmt.Sprintf(`<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
		<file poster="fixture" date="1700000000" subject="&quot;fixture.mkv&quot; yEnc (1/1)">
			<groups><group>test</group></groups>
			<segments><segment bytes="%d" number="1">video@example.test</segment></segments>
		</file></nzb>`, len(payload)))
	duplicateBlocked := func() bool {
		repeat := client.SubmitNZB(ctx, c, title, data)
		return repeat.Status == "blocked" && strings.Contains(repeat.Message, "already exists")
	}
	result := client.SubmitNZB(ctx, c, title, data)
	if result.Status != "submitted" {
		t.Fatal(result.Status, result.Message)
	}
	if f := client.CompletedFile(ctx, c, result.Hash); f.Status != "waiting" || !duplicateBlocked() {
		t.Fatal("unexpected queued state", f.Status)
	}
	restart()
	if f := client.CompletedFile(ctx, c, result.Hash); f.Status != "waiting" || !duplicateBlocked() {
		t.Fatal("lost queued job after NZBGet restart", f.Status)
	}
	close(release)
	for {
		f := client.CompletedFile(ctx, c, result.Hash)
		if f.Status == "waiting" && ctx.Err() == nil {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if f.Status != "ready" || !f.Usenet || f.Directory != filepath.Join(root, "dst") || f.Path != title {
			t.Fatal("unexpected history", f)
		}
		b, err := os.ReadFile(filepath.Join(f.Directory, f.Path, "fixture.mkv"))
		if err != nil || !bytes.Equal(b, payload) {
			t.Fatal("download contents", err)
		}
		restart()
		if recovered := client.CompletedFile(ctx, c, result.Hash); !reflect.DeepEqual(recovered, f) || !duplicateBlocked() {
			t.Fatal("lost job identity or allowed duplicate after history restart", recovered.Status)
		}
		break
	}
}

// The fixture contains a single article. 'A' encodes to 'k' without escaping.
func serveArticle(ctx context.Context, c net.Conn, data []byte, release <-chan struct{}) {
	defer c.Close()
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	fmt.Fprint(c, "200 fixture ready\r\n")
	s := bufio.NewScanner(c)
	for s.Scan() {
		switch s.Text() {
		case "ARTICLE <video@example.test>", "BODY <video@example.test>":
			select {
			case <-ctx.Done():
				return
			case <-release:
			}
			if strings.HasPrefix(s.Text(), "ARTICLE") {
				fmt.Fprint(c, "220 1 <video@example.test> article\r\nMessage-ID: <video@example.test>\r\n\r\n")
			} else {
				fmt.Fprint(c, "222 1 <video@example.test> body\r\n")
			}
			fmt.Fprintf(c, "=ybegin line=128 size=%d name=fixture.mkv\r\n", len(data))
			for i := 0; i < len(data); i += 128 {
				fmt.Fprint(c, strings.Repeat("k", 128), "\r\n")
			}
			fmt.Fprintf(c, "=yend size=%d crc32=%08x\r\n.\r\n", len(data), crc32.ChecksumIEEE(data))
		case "QUIT":
			return
		default:
			fmt.Fprint(c, "500 unsupported\r\n")
		}
	}
}
