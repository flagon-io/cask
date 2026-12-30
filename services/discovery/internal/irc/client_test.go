package irc

import (
	"bufio"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConfiguredIRC(t *testing.T) {
	path := filepath.Join(t.TempDir(), "irc.json")
	const config = `[{"address":"irc.example:6697","nick":"Cask","sasl_user":"operator","sasl_password":"fixture","channels":[{"id":"releases","name":"#news","bot":"announce","host":"fixture","pattern":"^NEW (?P<title>.+) ID:(?P<tmdb>[0-9]+)$"}]}]`
	for _, bad := range []string{
		config + " []", strings.Replace(config, "#news", "#news,private", 1),
		strings.Replace(config, "operator", "", 1), strings.Replace(config, "Cask", "Cask\\r\\nOPER", 1),
		strings.Replace(config, "?P<title>", "", 1), strings.Replace(config, "sasl_user", "sasl_username", 1),
		strings.Replace(config, "releases", "bad alias", 1),
	} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil || strings.Contains(err.Error(), "fixture") {
			t.Fatal("invalid configuration accepted or exposed")
		}
	}
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	networks, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	server.SetDeadline(time.Now().Add(3 * time.Second))
	result := make(chan error, 1)
	events := make(chan Notice, 10)
	ctx := t.Context()
	go func() { result <- networks[0].listen(ctx, client, events, func(string, string) {}) }()
	scanner := bufio.NewScanner(server)
	read := func(want string) {
		t.Helper()
		if !scanner.Scan() || scanner.Text() != want {
			t.Fatal("incorrect IRC handshake")
		}
	}
	send := func(line string) {
		t.Helper()
		if _, err := server.Write([]byte(line + "\r\n")); err != nil {
			t.Fatal(err)
		}
	}
	read("CAP REQ :sasl")
	read("NICK Cask")
	read("USER Cask 0 * :Cask")
	send(":server CAP Cask ACK :sasl")
	read("AUTHENTICATE PLAIN")
	send("AUTHENTICATE +")
	read("AUTHENTICATE " + base64.StdEncoding.EncodeToString([]byte("\x00operator\x00fixture")))
	send("PING :during-auth")
	read("PONG :during-auth")
	send(":server 903 Cask :ok")
	read("CAP END")
	send(":server 001 Cask :ok")
	read("JOIN #news")
	const text = ":announce!bot@fixture PRIVMSG #news :NEW The.Show.S02E04.WEB ID:42"
	send(text)
	send(":server 366 Cask #news :End")
	for _, pair := range [][2]string{{"announce", "other"}, {"@fixture", "@other"}, {"#news", "Cask"}, {"ID:42", "ID:0"}, {"The.Show", "https://example.invalid"}} {
		send(strings.Replace(text, pair[0], pair[1], 1))
	}
	send("@time=now :announce!bot@fixture NOTICE #news :NEW \x0304The.Show.S02E04.WEB\x0f ID:42")
	send(":server KICK #news Cask :bye")
	select {
	case <-result:
	case <-time.After(3 * time.Second):
		t.Fatal("did not reconnect after kick")
	}
	if len(events) != 1 {
		t.Fatal("bad announcement filtering", len(events))
	}
	if got := <-events; got != (Notice{Channel: "releases", Title: "The.Show.S02E04.WEB", TMDBID: 42}) {
		t.Fatal("incorrect release")
	}
}
