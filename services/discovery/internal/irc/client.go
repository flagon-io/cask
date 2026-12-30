// Package irc listens to configured release bots. It has no download,
// arbitrary command, message delivery or chat history interface.
package irc

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Network struct {
	Address      string    `json:"address"`
	Nick         string    `json:"nick"`
	Password     string    `json:"password,omitempty"`
	SASLUser     string    `json:"sasl_user,omitempty"`
	SASLPassword string    `json:"sasl_password,omitempty"`
	Channels     []Channel `json:"channels"`
}

type Channel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Key     string `json:"key,omitempty"`
	Bot     string `json:"bot"`
	Host    string `json:"host,omitempty"`
	Pattern string `json:"pattern"`
	re      *regexp.Regexp
}

type Notice struct {
	Channel, Title string
	TMDBID         int
}

var (
	alias        = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	nickname     = regexp.MustCompile(`^[A-Za-z_\[\]{}^|][A-Za-z0-9_\[\]{}^|-]{0,39}$`)
	channelName  = regexp.MustCompile(`^#[a-zA-Z0-9_#.-]{1,80}$`)
	invalid      = errors.New("invalid IRC configuration")
	disconnected = errors.New("IRC disconnected")
)

func token(s string) bool {
	return len(s) <= 200 && !strings.ContainsAny(s, " \r\n\x00\t,") && !strings.HasPrefix(s, ":")
}

// Configuration is local to discovery. Never return a parse error containing
// file contents or expose addresses, credentials or raw messages in status.
func Load(path string) ([]Network, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(b) > 65536 {
		return nil, invalid
	}
	var networks []Network
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&networks) != nil || d.Decode(new(any)) != io.EOF || len(networks) == 0 || len(networks) > 8 {
		return nil, invalid
	}
	ids := map[string]bool{}
	for _, n := range networks {
		host, p, err := net.SplitHostPort(n.Address)
		port, e := strconv.Atoi(p)
		if err != nil || e != nil || port < 1 || port > 65535 || host == "" || !nickname.MatchString(n.Nick) || !token(n.Password) || len(n.Channels) == 0 || len(n.Channels) > 12 {
			return nil, invalid
		}
		if (n.SASLUser == "") != (n.SASLPassword == "") || len(n.SASLUser)+len(n.SASLPassword) > 290 || strings.ContainsRune(n.SASLUser+n.SASLPassword, 0) {
			return nil, invalid
		}
		names := map[string]bool{}
		for i := range n.Channels {
			c := &n.Channels[i]
			if !alias.MatchString(c.ID) || ids[c.ID] || !channelName.MatchString(c.Name) || names[strings.ToLower(c.Name)] || !token(c.Key) || !nickname.MatchString(c.Bot) || len(c.Pattern) > 1024 {
				return nil, invalid
			}
			c.re, err = regexp.Compile(c.Pattern)
			if err != nil || c.re.SubexpIndex("title") < 1 {
				return nil, invalid
			}
			ids[c.ID] = true
			names[strings.ToLower(c.Name)] = true
		}
	}
	return networks, nil
}

var formatting = regexp.MustCompile("\x03(?:[0-9]{1,2}(?:,[0-9]{1,2})?)?|\x04(?:[a-fA-F0-9]{6}(?:,[a-fA-F0-9]{6})?)?|[\x00-\x1f\x7f]")

func (c Channel) parse(sender, text string) (Notice, bool) {
	var out Notice
	nick, mask, ok := strings.Cut(sender, "!")
	_, host, hasHost := strings.Cut(mask, "@")
	if !ok || !hasHost || !strings.EqualFold(nick, c.Bot) || c.Host != "" && !strings.EqualFold(host, c.Host) || !utf8.ValidString(text) {
		return out, false
	}
	m := c.re.FindStringSubmatch(formatting.ReplaceAllString(text, ""))
	if m == nil {
		return out, false
	}
	title := strings.TrimSpace(m[c.re.SubexpIndex("title")])
	if title == "" || len(title) > 1200 || strings.Contains(title, "://") {
		return out, false
	}
	if i := c.re.SubexpIndex("tmdb"); i >= 0 && m[i] != "" {
		id, err := strconv.ParseUint(m[i], 10, 31)
		if err != nil || id == 0 {
			return out, false
		}
		out.TMDBID = int(id)
	}
	out.Channel, out.Title = c.ID, title
	return out, true
}

type Status func(id, state string)

func (n Network) Run(ctx context.Context, events chan<- Notice, status Status) {
	backoff := 5 * time.Second
	for ctx.Err() == nil {
		for _, ch := range n.Channels {
			status(ch.ID, "connecting")
		}
		start := time.Now()
		dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: 15 * time.Second}, Config: &tls.Config{MinVersion: tls.VersionTLS12}}
		conn, err := dialer.DialContext(ctx, "tcp", n.Address)
		if err == nil {
			_ = n.listen(ctx, conn, events, status)
			conn.Close()
		}
		if time.Since(start) > 5*time.Minute {
			backoff = 5 * time.Second
		}
		for _, ch := range n.Channels {
			status(ch.ID, "retrying")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff + rand.N(backoff/2)):
		}
		backoff = min(5*time.Minute, backoff*2)
	}
}

func (n Network) listen(ctx context.Context, conn net.Conn, events chan<- Notice, status Status) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	send := func(line string) error {
		if len(line) > 510 || strings.ContainsAny(line, "\r\n\x00") {
			return disconnected
		}
		conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		_, err := io.WriteString(conn, line+"\r\n")
		return err
	}
	if n.Password != "" && send("PASS "+n.Password) != nil {
		return disconnected
	}
	const (
		ready = iota
		awaitAck
		awaitChallenge
		awaitResult
	)
	auth := ready
	if n.SASLUser != "" {
		auth = awaitAck
		if send("CAP REQ :sasl") != nil {
			return disconnected
		}
	}
	if send("NICK "+n.Nick) != nil || send("USER "+n.Nick+" 0 * :Cask") != nil {
		return disconnected
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 8192)
	registered := false
	joined := map[string]bool{}
	deadline := time.Now().Add(60 * time.Second)
	for ctx.Err() == nil {
		if len(joined) == len(n.Channels) {
			deadline = time.Now().Add(5 * time.Minute)
		}
		conn.SetReadDeadline(deadline)
		if !scanner.Scan() {
			return disconnected
		}
		line := scanner.Text()
		if strings.ContainsAny(line, "\x00\r") {
			return disconnected
		}
		if strings.HasPrefix(line, "@") {
			_, line, _ = strings.Cut(line, " ")
		}
		var prefix string
		if strings.HasPrefix(line, ":") {
			prefix, line, _ = strings.Cut(line[1:], " ")
		}
		head, text, _ := strings.Cut(line, " :")
		fields := strings.Fields(head)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "PING":
			if text == "" && len(fields) > 1 {
				text = fields[1]
			}
			if send("PONG :"+text) != nil {
				return disconnected
			}
		case "CAP":
			if auth == awaitAck && len(fields) >= 3 && fields[2] == "ACK" && text == "sasl" {
				if send("AUTHENTICATE PLAIN") != nil {
					return disconnected
				}
				auth = awaitChallenge
			} else if auth != ready {
				return disconnected
			}
		case "AUTHENTICATE":
			if auth != awaitChallenge || len(fields) != 2 || fields[1] != "+" {
				return disconnected
			}
			encoded := base64.StdEncoding.EncodeToString([]byte("\x00" + n.SASLUser + "\x00" + n.SASLPassword))
			if send("AUTHENTICATE "+encoded) != nil {
				return disconnected
			}
			auth = awaitResult
		case "903":
			if auth != awaitResult || send("CAP END") != nil {
				return disconnected
			}
			auth = ready
		case "001":
			if auth != ready || registered {
				return disconnected
			}
			registered = true
			for _, ch := range n.Channels {
				join := "JOIN " + ch.Name
				if ch.Key != "" {
					join += " " + ch.Key
				}
				if send(join) != nil {
					return disconnected
				}
			}
		case "JOIN", "366", "KICK", "PART":
			if !registered {
				continue
			}
			name := text
			if len(fields) > 1 {
				name = fields[1]
			}
			if fields[0] == "366" && len(fields) > 2 {
				name = fields[2]
			}
			nick, _, _ := strings.Cut(prefix, "!")
			if fields[0] == "KICK" {
				if len(fields) > 2 && strings.EqualFold(fields[2], n.Nick) {
					return disconnected
				}
				continue
			}
			if fields[0] != "366" && !strings.EqualFold(nick, n.Nick) {
				continue
			}
			if fields[0] == "PART" {
				return disconnected
			}
			for _, ch := range n.Channels {
				if strings.EqualFold(name, ch.Name) && !joined[ch.ID] {
					joined[ch.ID] = true
					status(ch.ID, "connected")
				}
			}
		case "PRIVMSG", "NOTICE":
			if len(fields) != 2 {
				continue
			}
			for _, ch := range n.Channels {
				if !joined[ch.ID] || !strings.EqualFold(fields[1], ch.Name) {
					continue
				}
				if event, ok := ch.parse(prefix, text); ok {
					select {
					case events <- event:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
			}
		case "ERROR", "433", "464", "471", "473", "474", "475", "904", "905", "906", "907":
			return disconnected
		}
	}
	return ctx.Err()
}
