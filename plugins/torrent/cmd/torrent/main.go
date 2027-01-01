// Standalone internal torrent engine. No Cask credentials, provider access or library mount.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

const maxMeta = 4 << 20

var hashPattern = regexp.MustCompile("^[0-9a-f]{40}$")
var mimeFor = map[string]string{".webm": "video/webm", ".mp4": "video/mp4", ".m4v": "video/mp4", ".mkv": "video/x-matroska"}

type engine struct {
	client     *torrent.Client
	dataDir    string
	mu         sync.Mutex
	jobs       map[string]*transfer
	dir, token string
	streams    chan struct{}
}
type transfer struct {
	cache        string
	last         time.Time
	active       int
	closeStorage func() error
	torrent      *torrent.Torrent
	name, hash   string
	size         int64
	edges        []int
}
type snapshot struct {
	Peers      int    `json:"peers"`
	Hash       string `json:"hash"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	Downloaded int64  `json:"downloaded"`
	Ready      int    `json:"ready"`
	Required   int    `json:"required"`
	Complete   bool   `json:"complete"`
}

func (t *transfer) status() snapshot {
	s := snapshot{Peers: t.torrent.Stats().ActivePeers, Hash: t.hash, Name: t.name, Bytes: t.size, Downloaded: t.torrent.BytesCompleted(), Required: len(t.edges), Complete: t.torrent.Complete().Bool()}
	for _, i := range t.edges {
		state := t.torrent.PieceState(i)
		if state.Complete && !state.Checking && !state.Hashing && !state.Marking {
			s.Ready++
		}
	}
	return s
}
func config(dir string) *torrent.ClientConfig {
	cfg := torrent.NewDefaultClientConfig()
	cfg.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: dir, DisableMmap: true, TorrentDirMaker: func(base string, _ *metainfo.Info, hash metainfo.Hash) string {
		return filepath.Join(base, hash.HexString())
	}})
	cfg.DataDir = dir
	cfg.NoDefaultPortForwarding = true
	cfg.DisableTrackers = true
	cfg.DisableWebseeds = true
	cfg.DisableWebtorrent = true
	cfg.DisablePEX = true
	cfg.Seed = true
	cfg.Slogger = slog.New(slog.NewTextHandler(io.Discard, nil))
	return cfg
}

func persist(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), filepath.Join(dir, name))
}

// Require known v1 metadata up front. Never accept arbitrary magnets,
// tracker credentials, paths, web seeds or links in a media directory.
func (e *engine) add(hash string, data []byte, restoring bool) (*transfer, int) {
	return e.open(hash, data, restoring, false)
}
func (e *engine) open(hash string, data []byte, restoring, temporary bool) (*transfer, int) {
	if !hashPattern.MatchString(hash) || len(data) > maxMeta {
		return nil, 400
	}
	mi, err := metainfo.Load(bytes.NewReader(data))
	if err != nil || mi.HashInfoBytes().HexString() != hash {
		return nil, 400
	}
	info, err := mi.UnmarshalInfo()
	if err != nil || info.HasV2() || info.Private != nil && *info.Private || info.NameUtf8 != "" || info.Attr != "" || len(info.SymlinkPath) > 0 || len(info.Files) != 0 || info.Length <= 0 || info.Length > 256<<30 ||
		info.PieceLength < 16384 || info.PieceLength > 16<<20 || int64(len(info.Pieces)) != 20*(1+(info.Length-1)/info.PieceLength) {
		return nil, 422
	}
	name := info.Name
	if len(name) > 240 || !utf8.ValidString(name) || strings.TrimSpace(name) != name || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 || mimeFor[strings.ToLower(filepath.Ext(name))] == "" {
		return nil, 422
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if j := e.jobs[hash]; j != nil {
		if temporary && j.cache != "" {
			j.last = time.Now()
			return j, 200
		}
		if !temporary && j.cache != "" && j.active == 0 {
			e.discard(j)
		} else {
			return nil, 409
		}
	}
	if len(e.jobs) >= 100 {
		return nil, 429
	}
	if !restoring && !temporary {
		if _, err := os.Lstat(filepath.Join(e.dataDir, hash)); !errors.Is(err, os.ErrNotExist) {
			return nil, 409
		}
		// Keep only the checked info dictionary. Startup revalidates every record.
		var b bytes.Buffer
		clean := metainfo.MetaInfo{InfoBytes: mi.InfoBytes}
		if clean.Write(&b) != nil || persist(e.dir, hash+".torrent", b.Bytes()) != nil {
			return nil, 503
		}
	}
	spec := &torrent.TorrentSpec{}
	spec.InfoHash = mi.HashInfoBytes()
	spec.InfoBytes = mi.InfoBytes
	j := &transfer{hash: hash, name: name, size: info.Length}
	if temporary {
		total := info.Length
		count := 1
		for _, other := range e.jobs {
			if other.cache != "" {
				total += other.size
				count++
			}
		}
		if count > 4 || total > e.cacheLimit() {
			return nil, 429
		}
		dir, err := os.MkdirTemp(e.dataDir, ".stream-")
		if err != nil {
			return nil, 503
		}
		store := storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: dir, DisableMmap: true})
		j.cache, j.last, j.closeStorage = dir, time.Now(), store.Close
		spec.Storage = store
	}
	t, fresh, err := e.client.AddTorrentSpec(spec)
	if err != nil || !fresh {
		if temporary {
			e.discard(j)
		}
		return nil, 503
	}
	j.torrent = t
	n := t.NumPieces()
	// Front-load headers and the tail index. A seeking reader takes higher
	// priority than these pieces. Remaining data downloads in the background.
	for i := 0; i < n; i++ {
		if int64(i)*info.PieceLength < 1<<20 || int64(i+1)*info.PieceLength > info.Length-(512<<10) {
			j.edges = append(j.edges, i)
		}
	}
	if !temporary {
		t.DownloadAll()
	}
	for _, i := range j.edges {
		t.Piece(i).SetPriority(torrent.PiecePriorityHigh)
	}
	e.jobs[hash] = j
	return j, 201
}
func (e *engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if e.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+e.token)) != 1 {
		w.WriteHeader(401)
		return
	}
	if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/v1/streams/") {
		hash := strings.TrimPrefix(r.URL.Path, "/v1/streams/")
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMeta))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		j, status := e.open(hash, data, false, true)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if j != nil {
			json.NewEncoder(w).Encode(j.status())
		}
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v1/torrents/")
	if path == r.URL.Path {
		w.WriteHeader(404)
		return
	}
	if path == "" && r.Method == "GET" {
		rows := []snapshot{}
		e.mu.Lock()
		for _, j := range e.jobs {
			if j.cache == "" {
				rows = append(rows, j.status())
			}
		}
		e.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(rows)
		return
	}
	hash, stream := strings.CutSuffix(path, "/stream")
	if !hashPattern.MatchString(hash) {
		w.WriteHeader(404)
		return
	}
	if r.Method == "POST" && !stream {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMeta))
		if err != nil {
			w.WriteHeader(400)
			return
		}
		j, status := e.add(hash, data, false)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if j != nil {
			json.NewEncoder(w).Encode(j.status())
		}
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		w.WriteHeader(405)
		return
	}
	e.mu.Lock()
	j := e.jobs[hash]
	if j != nil && j.cache != "" {
		if r.Header.Get("X-Cask-Temporary") != "true" {
			j = nil
		} else {
			j.last = time.Now()
			j.active++
			defer func() { e.mu.Lock(); j.active--; j.last = time.Now(); e.mu.Unlock() }()
		}
	}
	e.mu.Unlock()
	if j == nil {
		w.WriteHeader(404)
		return
	}
	s := j.status()
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s)
		return
	}
	if s.Ready != s.Required {
		w.WriteHeader(409)
		return
	}
	if strings.Contains(r.Header.Get("Range"), ",") {
		w.WriteHeader(416)
		return
	}
	select {
	case e.streams <- struct{}{}:
		defer func() { <-e.streams }()
	default:
		w.WriteHeader(503)
		return
	}
	reader := j.torrent.NewReader()
	defer reader.Close()
	reader.SetReadahead(4 << 20)
	// Responsive mode is deliberately off. Only hash-verified pieces may reach a viewer.
	w.Header().Set("Content-Type", mimeFor[strings.ToLower(filepath.Ext(s.Name))])
	http.ServeContent(w, r, "media", time.Time{}, &boundedReader{reader, r.Context()})
}

type boundedReader struct {
	torrent.Reader
	ctx context.Context
}

func (b *boundedReader) Read(p []byte) (int, error) {
	ctx, cancel := context.WithTimeout(b.ctx, 30*time.Second)
	defer cancel()
	b.SetContext(ctx)
	return b.Reader.Read(p)
}

func main() {
	const dir = "/state"
	key, err := os.ReadFile(dir + "/token")
	if len(os.Args) == 2 && os.Args[1] == "show-token" {
		if err != nil || len(key) != 64 {
			log.Fatal("Cannot open engine credentials")
		}
		fmt.Println(string(key))
		return
	}
	if errors.Is(err, os.ErrNotExist) {
		key = []byte(hex.EncodeToString(randBytes()))
		err = persist(dir, "token", key)
	}
	if err != nil || len(key) != 64 {
		log.Fatal("Cannot open engine credentials")
	}
	cfg := config("/downloads/cask-torrent")
	if os.Getenv("CASK_TORRENT_OFFLINE") == "true" {
		cfg.SetListenAddr("127.0.0.1:51413")
		cfg.NoDHT, cfg.DisableIPv6, cfg.DisableUTP = true, true, true
	}
	client, err := torrent.NewClient(cfg)
	if err != nil {
		log.Fatal("Cannot initialize torrent engine")
	}
	defer client.Close()
	e := &engine{client: client, dataDir: cfg.DataDir, token: string(key), jobs: map[string]*transfer{}, dir: dir, streams: make(chan struct{}, 4)}
	files, err := filepath.Glob(dir + "/*.torrent")
	if err != nil {
		log.Fatal("Cannot load transfer state")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			log.Fatal("Cannot read transfer state")
		}
		if _, status := e.add(strings.TrimSuffix(filepath.Base(file), ".torrent"), data, true); status != 201 {
			log.Fatal("Cannot restore transfer")
		}
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := range ticker.C {
			e.expire(now)
		}
	}()
	server := http.Server{Addr: ":8091", Handler: e, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 6 * time.Hour, IdleTimeout: 45 * time.Second}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	server.BaseContext = func(net.Listener) context.Context { return stop }
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case <-stop.Done():
		// The cancelled base context releases blocked readers before cache cleanup.
		ctx, finish := context.WithTimeout(context.Background(), 5*time.Second)
		defer finish()
		if server.Shutdown(ctx) == nil {
			e.clearCache()
		}
	case <-done:
		log.Fatal("Torrent engine stopped")
	}
}
func randBytes() []byte { var b [32]byte; rand.Read(b[:]); return b[:] }
