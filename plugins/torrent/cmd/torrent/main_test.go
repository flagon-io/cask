package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
	"golang.org/x/time/rate"
)

func localClient(t *testing.T, dir string, seed bool) *torrent.Client {
	t.Helper()
	cfg := config(dir).SetListenAddr("127.0.0.1:0")
	cfg.NoDHT = true
	cfg.DisableIPv6 = true
	cfg.DisableUTP = true
	if !seed {
		cfg.DownloadRateLimiter = rate.NewLimiter(1<<20, 128<<10)
	}
	c, err := torrent.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func TestVerifiedStreaming(t *testing.T) {
	data := make([]byte, 12<<20)
	rand.Read(data)
	info := metainfo.Info{Name: "Sample.webm", Length: int64(len(data)), PieceLength: 64 << 10}
	for off := 0; off < len(data); off += 65536 {
		hash := sha1.Sum(data[off : off+65536])
		info.Pieces = append(info.Pieces, hash[:]...)
	}
	raw, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{InfoBytes: raw}
	hash := mi.HashInfoBytes().HexString()
	var b bytes.Buffer
	if mi.Write(&b) != nil {
		t.Fatal("encode")
	}
	seed := t.TempDir()
	if os.Mkdir(filepath.Join(seed, hash), 0700) != nil || os.WriteFile(filepath.Join(seed, hash, info.Name), data, 0600) != nil {
		t.Fatal("prepare")
	}
	c := localClient(t, seed, true)
	source, err := c.AddTorrent(&mi)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-source.Complete().On():
	case <-time.After(8 * time.Second):
		t.Fatal("seeder unavailable")
	}
	dir := t.TempDir()
	e := engine{dataDir: dir, client: localClient(t, dir, false), dir: t.TempDir(), jobs: map[string]*transfer{}, token: "fixture", streams: make(chan struct{}, 2)}
	request := func(method, suffix, interval, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/v1/torrents/"+hash+suffix, bytes.NewReader(b.Bytes()))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if interval != "" {
			r.Header.Set("Range", interval)
		}
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		return w
	}
	if request("POST", "", "", "").Code != 401 || len(e.jobs) != 0 {
		t.Fatal("unauthorized creation")
	}
	t.Setenv("CASK_STREAM_CACHE_GIB", "0")
	if _, status := e.open(hash, b.Bytes(), false, true); status != 429 {
		t.Fatal("temporary cache budget not applied")
	}
	t.Setenv("CASK_STREAM_CACHE_GIB", "1")
	cached, status := e.open(hash, b.Bytes(), false, true)
	if status != 201 || cached.cache == "" || request("GET", "", "", "fixture").Code != 404 {
		t.Fatal("temporary stream exposed as a download")
	}
	if _, err := os.Stat(filepath.Join(e.dir, hash+".torrent")); !os.IsNotExist(err) {
		t.Fatal("persistent torrent created")
	}
	if again, status := e.open(hash, b.Bytes(), false, true); again != cached || status != 200 {
		t.Fatal("duplicate temporary torrent")
	}
	cached.active++
	e.expire(time.Now().Add(time.Hour))
	if e.jobs[hash] != cached {
		t.Fatal("active stream was discarded")
	}
	cached.active--
	e.expire(time.Now().Add(time.Hour))
	if _, err := os.Stat(cached.cache); !os.IsNotExist(err) {
		files, _ := os.ReadDir(cached.cache)
		t.Fatalf("stream cache still exists: %v", files)
	}
	if request("POST", "", "", "fixture").Code != 201 || request("POST", "", "", "fixture").Code != 409 {
		t.Fatal("create-only")
	}
	j := e.jobs[hash]
	if request("GET", "/stream", "bytes=0-99", "fixture").Code != 409 {
		t.Fatal("unverified bytes served")
	}
	n := j.torrent.NumPieces()
	if j.torrent.PieceState(0).Priority <= j.torrent.PieceState(n/2).Priority || j.torrent.PieceState(n-1).Priority <= j.torrent.PieceState(n/2).Priority {
		t.Fatal("front and tail priority")
	}
	j.torrent.AddPeers([]torrent.PeerInfo{{Addr: c.ListenAddrs()[0]}})
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		s := j.status()
		if s.Ready == s.Required {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s := j.status()
	if s.Ready < s.Required || s.Complete || s.Downloaded >= s.Bytes {
		t.Fatal("not ready during download", s)
	}
	for interval, expected := range map[string][]byte{"bytes=0-65535": data[:65536], "bytes=-65536": data[len(data)-65536:], "bytes=6291456-6356991": data[6291456:6356992]} {
		w := request(http.MethodGet, "/stream", interval, "fixture")
		if w.Code != 206 || !bytes.Equal(w.Body.Bytes(), expected) {
			t.Fatal(interval, w.Code, w.Body.Len())
		}
	}
	if request("GET", "/stream", "bytes=0-3,6-8", "fixture").Code != 416 {
		t.Fatal("multiple ranges")
	}
	if request("GET", "/stream", "bytes=0-99", "").Code != 401 {
		t.Fatal("anonymous stream")
	}
	select {
	case <-j.torrent.Complete().On():
	case <-time.After(25 * time.Second):
		t.Fatal("incomplete")
	}
	reader := j.torrent.NewReader()
	defer reader.Close()
	all, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(data, all) {
		t.Fatal("payload mismatch")
	}
	t.Log("verified opening, tail and seek ranges before completion", s.Downloaded, s.Bytes)
}
