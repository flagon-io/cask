package adapter

import (
	"crypto/sha1"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func testInfoHash(info string) string { return fmt.Sprintf("%x", sha1.Sum([]byte(info))) }

const torrentTail = "4:name4:Demo12:piece lengthi16384e6:pieces20:01234567890123456789e"
const movieInfo = "d6:lengthi7e" + torrentTail
const packInfo = "d5:filesld6:lengthi7e4:pathl5:a.mkveee" + torrentTail

func verifyTorrent(data []byte, hash string, size int64) (Torrent, error) {
	return verifyTorrentForSource(data, hash, size, Connection{})
}

func TestVerifyTorrent(t *testing.T) {
	for _, info := range []string{movieInfo, packInfo} {
		f, err := verifyTorrent([]byte("d8:announce6:secret4:info"+info+"8:url-list6:secrete"), testInfoHash(info), 7)
		if err != nil || string(f.data) != "d4:info"+info+"e" {
			t.Fatal("unexpected upload", err)
		}
	}
	for _, bad := range []string{
		strings.Replace(movieInfo, "i7e", "i07e", 1),
		strings.Replace(movieInfo, "4:Demo", "2:..", 1),
		strings.Replace(movieInfo, "i7e", "i7e6:lengthi7e", 1),
		strings.Replace(movieInfo, "i16384e", "i1e", 1),
		strings.TrimSuffix(movieInfo, "e") + "7:privatei1ee",
		strings.TrimSuffix(movieInfo, "e") + "6:source6:secrete",
		strings.Replace(packInfo, "5:a.mkv", "2:..", 1),
		strings.Replace(packInfo, "5:a.mkv", "4:/tmp", 1),
		strings.Repeat("l", 40) + movieInfo + strings.Repeat("e", 40),
	} {
		if _, err := verifyTorrent([]byte("d4:info"+bad+"e"), testInfoHash(bad), 7); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, raw := range []string{"d4:info" + movieInfo + "eextra", "d4:info" + movieInfo, "d4:info" + packInfo + "e", "d4:info" + movieInfo + "4:info" + movieInfo + "e"} {
		if _, err := verifyTorrent([]byte(raw), testInfoHash(movieInfo), 7); err == nil {
			t.Error("accepted changed torrent")
		}
	}
	if _, err := verifyTorrent([]byte("d4:info"+movieInfo+"e"), testInfoHash(movieInfo), 8); err == nil {
		t.Error("accepted changed size")
	}
}

func TestQbitTorrentUpload(t *testing.T) {
	hash := testInfoHash(movieInfo)
	raw := "d4:info" + movieInfo + "e"
	file, err := verifyTorrent([]byte(raw), hash, 7)
	if err != nil {
		t.Fatal(err)
	}
	var writes atomic.Int32
	q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			if writes.Load() == 0 {
				fmt.Fprint(w, "[]")
			} else {
				fmt.Fprintf(w, `[{"hash":"%s"}]`, hash)
			}
			return
		}
		writes.Add(1)
		part, h, err := r.FormFile("torrents")
		if err != nil {
			t.Error(err)
			return
		}
		defer part.Close()
		b, _ := io.ReadAll(part)
		if h.Filename != hash+".torrent" || string(b) != raw || r.FormValue("savepath") != "/tv" || r.FormValue("urls") != "" {
			t.Error("unexpected multipart upload")
		}
		fmt.Fprint(w, "Ok.")
	})
	for _, want := range []string{"submitted", "blocked"} {
		if res := q.SubmitTorrent(t.Context(), c, file, "/tv"); res.Status != want || writes.Load() != 1 {
			t.Fatal(res)
		}
	}
}

func TestPrivateTorrentOrigin(t *testing.T) {
	const trusted = "https://tracker.example:8443"
	c := Connection{PrivateTrackerOrigin: trusted}
	for _, raw := range []string{"", "http://tracker.example", "https://user@tracker.example", "https://tracker.example/secret", "https://tracker.example?passkey=hidden", "https://tracker.example#fragment", "https://tracker.example:65536", "https://tracker.example:0", "https://tracker.example:", "https://tracker.example\\path", "https://tracker.example%2Fpath"} {
		if ValidTrackerOrigin(raw) {
			t.Fatal("accepted invalid origin")
		}
	}
	for _, base := range []string{movieInfo, packInfo} {
		private := strings.TrimSuffix(base, "e") + "7:privatei1e6:source4:Demoe"
		const announce = trusted + "/passkey/announce?x=1"
		meta := func(url, info string) []byte {
			return []byte(fmt.Sprintf("d8:announce%d:%s13:announce-listll6:secretee4:info%s8:url-list6:secrete", len(url), url, info))
		}
		hash := testInfoHash(private)
		file, err := verifyTorrentForSource(meta(announce, private), hash, 7, c)
		if err != nil || file.hash != hash || string(file.data) != fmt.Sprintf("d8:announce%d:%s4:info%se", len(announce), announce, private) {
			t.Fatal("unexpected private upload", err)
		}
		for _, url := range []string{"", trusted, trusted + "/a#fragment", trusted + "/a\nb", trusted + "/\\bad", "https://tracker.example/announce", trusted + "@other.example/announce", "https://tracker.example.other:8443/announce", "https://other.example/announce", "http://tracker.example:8443/announce", trusted + "/" + strings.Repeat("x", 4096)} {
			if _, err := verifyTorrentForSource(meta(url, private), hash, 7, c); err == nil {
				t.Fatal("accepted untrusted announce")
			}
		}
		if _, err := verifyTorrent(meta(announce, private), hash, 7); err == nil {
			t.Fatal("private uploads must be opt in")
		}
		if _, err := verifyTorrentForSource(meta(announce, base), testInfoHash(base), 7, c); err == nil {
			t.Fatal("public torrent on a private source")
		}
		if _, err := verifyTorrentForSource(meta(announce, private), hash, 8, c); err == nil {
			t.Fatal("changed size")
		}
		if _, err := verifyTorrentForSource(meta(announce, private), testInfoHash(base), 7, c); err == nil {
			t.Fatal("changed identity")
		}
	}
}

func TestPrivateTrackerTiers(t *testing.T) {
	const origin = "https://tracker.example"
	const primary = origin + "/announce"
	const backup = origin + "/backup?passkey=fixture"
	const third = origin + "/third"
	enc := func(u string) string { return fmt.Sprintf("%d:%s", len(u), u) }
	tier := func(entries string) string { return "l" + entries + "e" }
	private := strings.TrimSuffix(packInfo, "e") + "7:privatei1ee"
	hash := testInfoHash(private)
	check := func(raw, want string) {
		t.Helper()
		prefix := "d8:announce" + enc(primary) + "13:announce-list"
		suffix := "4:info" + private + "e"
		file, err := verifyTorrentForSource([]byte(prefix+tier(raw)+suffix), hash, 7, Connection{PrivateTrackerOrigin: origin})
		if err != nil || file.hash != hash || string(file.data) != prefix+tier(want)+suffix {
			t.Fatal("incorrect sanitized tracker tiers", err)
		}
	}
	a, b, c := enc(primary), enc(backup), enc(third)
	bad := enc("https://tracker.example.other/secret") + enc("http://tracker.example/announce") + enc(origin+":8443/announce") + enc("https://user@tracker.example/announce")
	check(tier(a+bad)+tier(bad)+tier(b+c+b)+tier(a), tier(a)+tier(b+c))
	check("i1e"+tier(bad+b)+tier(c), tier(a)+tier(b)+tier(c))
	var raw, want string
	for i := 0; i < 22; i++ {
		entry := tier(enc(fmt.Sprintf("%s/%d", origin, i)))
		raw += entry
		if i < 15 {
			want += entry
		}
	}
	check(raw, tier(a)+want)
	check(raw+tier(a), want+tier(a))
}
