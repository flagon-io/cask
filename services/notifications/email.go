package notifications

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/notifications/contract"
)

func validAddress(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, "\r\n\x00<>") {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Address == s
}
func (d destination) validEndpoint() bool {
	if d.Provider == "gotify" || d.Provider == "webhook" {
		return receiverName.MatchString(d.Receiver) && validReceiver(receiver{Provider: d.Provider, URL: d.TargetURL}) && receiverToken.MatchString(d.Webhook) && d.SMTPMode == "" && d.SMTPHost == "" && d.SMTPUser == "" && d.Sender == "" && d.Recipient == ""
	}
	if d.Receiver != "" || d.TargetURL != "" {
		return false
	}
	if d.Provider != "email" {
		return d.SMTPMode == "" && d.SMTPHost == "" && d.SMTPUser == "" && d.Sender == "" && validAgent(d.Provider, d.Webhook, d.Recipient)
	}
	switch d.SMTPHost {
	case "smtp.gmail.com", "smtp.mail.yahoo.com", "smtp.mail.me.com", "smtp.fastmail.com", "smtp.sendgrid.net", "smtp.mailgun.org", "smtp-relay.brevo.com":
	default:
		return false
	}
	return (d.SMTPMode == "tls" || d.SMTPMode == "starttls") && validAddress(d.Sender) && validAddress(d.Recipient) && len(d.SMTPUser) > 0 && len(d.SMTPUser) <= 254 && len(d.Webhook) > 0 && len(d.Webhook) <= 256 && !strings.ContainsAny(d.SMTPUser+d.Webhook, "\r\n\x00")
}

func sendEmail(ctx context.Context, d destination, e contract.Event) outcome {
	port := "587"
	if d.SMTPMode == "tls" {
		port = "465"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(d.SMTPHost, port))
	if err != nil {
		return outcome{message: "Cannot reach the SMTP server", retry: true}
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return outcome{message: "SMTP connection failed", retry: true}
	}
	err = submitEmail(conn, &tls.Config{ServerName: d.SMTPHost, MinVersion: tls.VersionTLS12}, d, e)
	if err == nil {
		return outcome{}
	}
	var status *textproto.Error
	if errors.As(err, &status) && status.Code >= 500 {
		if status.Code == 535 {
			return outcome{message: "Check SMTP username and password", invalid: true}
		}
		return outcome{message: "SMTP server rejected the message. Check the sender and recipient."}
	}
	return outcome{message: "SMTP connection or encrypted submission failed", retry: true}
}

func submitEmail(conn net.Conn, config *tls.Config, d destination, e contract.Event) error {
	if d.SMTPMode == "tls" {
		secure := tls.Client(conn, config)
		if err := secure.Handshake(); err != nil {
			return err
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, d.SMTPHost)
	if err != nil {
		return err
	}
	defer client.Close()
	if d.SMTPMode == "starttls" {
		if err = client.StartTLS(config); err != nil {
			return err
		}
	}
	if _, ok := client.TLSConnectionState(); !ok {
		return errors.New("SMTP requires TLS")
	}
	if err = client.Auth(smtp.PlainAuth("", d.SMTPUser, d.Webhook, d.SMTPHost)); err != nil {
		return err
	}
	if err = client.Mail(d.Sender); err != nil {
		return err
	}
	if err = client.Rcpt(d.Recipient); err != nil {
		return err
	}
	// The subject comes from the event type. User-supplied titles stay in the body.
	title, details, _ := message(e)
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: Cask <%s>\r\nTo: %s\r\nSubject: Cask - %s\r\nDate: %s\r\nMessage-ID: <%s@cask.local>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", d.Sender, d.Recipient, title, e.Time.UTC().Format(time.RFC1123Z), e.ID)
	enc := quotedprintable.NewWriter(&b)
	if _, err = enc.Write([]byte(details)); err != nil {
		return err
	}
	if err = enc.Close(); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write(b.Bytes()); err != nil {
		return err
	}
	// Successful DATA acknowledgement is final even if QUIT fails.
	if err = w.Close(); err != nil {
		return err
	}
	_ = client.Quit()
	return nil
}
