package notifications

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"github.com/flagon-io/cask/services/notifications/contract"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmailSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	id := uuid(t)
	input := contract.DestinationInput{DestinationConfig: contract.DestinationConfig{Name: "Example", Provider: "email", SMTPMode: "starttls", SMTPHost: "smtp.gmail.com", SMTPUser: "named-user", Credential: "fixture-password", Recipient: "example@example.net", Sender: "test@example.net", Events: []string{"request.approved"}}}
	bad := input
	bad.SMTPHost = "localhost"
	if _, err = s.Save(id, bad); err == nil {
		t.Fatal("untrusted relay accepted")
	}
	bad = input
	bad.Sender += "\r\nBcc: another@example.com"
	if _, err = s.Save(id, bad); err == nil {
		t.Fatal("header injection accepted")
	}
	if _, err = s.Save(id, input); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, "")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(s.Overview())
	for _, v := range []string{input.Credential, input.Sender, input.SMTPUser, input.Recipient} {
		if strings.Contains(string(body), v) {
			t.Fatal("leaked email settings")
		}
	}
	input.Revision = 1
	input.Sender, input.SMTPUser, input.Recipient, input.Credential = "", "", "", ""
	input.SMTPHost = "smtp.fastmail.com"
	if _, err = s.Save(id, input); err == nil {
		t.Fatal("credential redirected")
	}
	input.SMTPHost = "smtp.gmail.com"
	input.Enabled = true
	if _, err = s.Save(id, input); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedSMTP(t *testing.T) {
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	for _, mode := range []string{"starttls", "tls"} {
		t.Run(mode, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			done := make(chan error, 1)
			go func() {
				c, err := listener.Accept()
				if err != nil {
					done <- err
					return
				}
				defer c.Close()
				c.SetDeadline(time.Now().Add(4 * time.Second))
				done <- smtpFixture(c, server.TLS, mode)
			}()
			c, err := net.Dial("tcp", listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(4 * time.Second))
			d := destination{Destination: contract.Destination{SMTPMode: mode, SMTPHost: "example.com"}, SMTPUser: "user", Webhook: "password", Sender: "from@example.com", Recipient: "to@example.com"}
			err = submitEmail(c, &tls.Config{RootCAs: roots, ServerName: d.SMTPHost}, d, requestEvent(t, time.Now()))
			if err != nil {
				t.Fatal(err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func smtpFixture(c net.Conn, config *tls.Config, mode string) error {
	if mode == "tls" {
		c = tls.Server(c, config)
	}
	fmt.Fprint(c, "220 local test\r\n")
	reader := bufio.NewReader(c)
	exchange := func(prefix, response string) error {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, prefix) {
			return fmt.Errorf("expected %s", prefix)
		}
		_, err = fmt.Fprint(c, response+"\r\n")
		return err
	}
	if mode == "starttls" {
		if err := exchange("EHLO", "250-test\r\n250 STARTTLS"); err != nil {
			return err
		}
		if err := exchange("STARTTLS", "220 ready"); err != nil {
			return err
		}
		c = tls.Server(c, config)
		reader = bufio.NewReader(c)
	}
	for _, step := range [][2]string{{"EHLO", "250-test\r\n250 AUTH PLAIN"}, {"AUTH PLAIN ", "235 ok"}, {"MAIL FROM:<from@example.com>", "250 ok"}, {"RCPT TO:<to@example.com>", "250 ok"}, {"DATA", "354 go"}} {
		if err := exchange(step[0], step[1]); err != nil {
			return err
		}
	}
	var body strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if line == ".\r\n" {
			break
		}
		body.WriteString(line)
	}
	if !strings.Contains(body.String(), "Subject: Cask - Media requested") || !strings.Contains(body.String(), "Movie @everyone") {
		return fmt.Errorf("missing message")
	}
	fmt.Fprint(c, "250 accepted\r\n")
	return exchange("QUIT", "221 done")
}
