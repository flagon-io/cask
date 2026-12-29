package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestChooseTorrentVideo(t *testing.T) {
	downloads, library := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(downloads, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(downloads, "private", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("first.mkv", "aaaa")
	write("second.mkv", "bbbb")
	write("Other.2026.mkv", "cccc")
	var available atomic.Bool
	hash := strings.Repeat("a", 40)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer internal" || r.Method != "POST" {
			t.Error("missing service auth")
		}
		switch r.URL.Path {
		case "/v1/movie/completion":
			var lookup acquisition.TransferLookup
			if json.NewDecoder(r.Body).Decode(&lookup) != nil || lookup.Hash != hash || lookup.ClientRevision != 1 {
				t.Error("changed transfer")
			}
			out := acquisition.TransferFile{Status: "ambiguous", Directory: "/done/private"}
			for _, name := range []string{"first.mkv", "second.mkv", "Other.2026.mkv"} {
				out.Videos = append(out.Videos, acquisition.TorrentVideo{Name: name, Path: name, Size: 4})
			}
			json.NewEncoder(w).Encode(out)
		case "/v1/availability":
			if r.URL.Query().Get("fresh") != "true" {
				t.Error("cached ownership check")
			}
			state := "managed"
			if available.Load() {
				state = "no_match"
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 123}, State: state}}})
		case "/v1/availability/invalidate":
			w.Write([]byte("{}"))
		default:
			t.Error("unexpected remote operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	statePath := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(statePath, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", downloads, library) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	id := strings.Repeat("a", 32)
	s.state.Requests = []contract.Request{movieApproval(id)}
	j, _ := newJob(contract.FulfillmentRoute{Kind: "movie"})
	client, _ := ident.NewV7()
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: client, ClientRevision: 1, ReleaseID: strings.Repeat("f", 64)}
	j.Hash, j.ClientBinding, j.Display.Native, j.ImportMode = hash, strings.Repeat("b", 64), true, "copy"
	updateJob(&j, "waiting", "Waiting")
	putJob(&s.state, id, j)
	run := func(status string) {
		t.Helper()
		if ok, err := s.importOne(t.Context()); !ok || err != nil {
			t.Fatal("worker", err)
		}
		s = open()
		if got := s.state.Jobs[id]; got.Display.Status != status || got.Hash != hash {
			t.Fatalf("expected %s, got %+v", status, got.Display)
		}
	}
	run("import_failed")
	review := func() contract.TorrentVideoWrite {
		t.Helper()
		rev := s.state.Jobs[id].Display.Revision
		options, err := s.reviewVideos(t.Context(), j.Display.ID, rev)
		if err != nil || len(options.Videos) != 2 || options.Videos[1].Name != "second.mkv" {
			t.Fatalf("review: %+v %v", options, err)
		}
		raw, _ := json.Marshal(options)
		if strings.Contains(string(raw), "private") || strings.Contains(string(raw), hash) {
			t.Fatal("leaked path or hash")
		}
		return contract.TorrentVideoWrite{Revision: rev, TorrentVideoChoice: contract.TorrentVideoChoice{Key: options.Videos[1].Key}}
	}
	choose := func(in contract.TorrentVideoWrite, want bool) {
		t.Helper()
		_, err := s.chooseVideo(t.Context(), j.Display.ID, in)
		if (err == nil) != want {
			t.Fatalf("choice expected %v, err %v", want, err)
		}
		s = open()
	}
	stale := review()
	write("second.mkv", "xxxx")
	choose(stale, false)
	current := review()
	choose(current, true)
	choose(current, false)
	write("second.mkv", "yyyy")
	run("import_failed")
	choose(review(), true)
	run("import_failed")
	if !s.state.Jobs[id].Display.CanChooseVideo || len(s.state.Outbox) != 3 || !strings.Contains(s.state.Jobs[id].Display.Message, "manager") {
		t.Fatal("missed ownership conflict")
	}
	for _, event := range s.state.Outbox {
		if event.Type != "request.failed" || event.Subject != id {
			t.Fatal("unexpected event before a successful import")
		}
	}
	available.Store(true)
	if _, err := s.queueImport(id, contract.ImportAction{Revision: s.state.Jobs[id].Display.Revision, ImportConfig: contract.ImportConfig{Mode: "copy"}}); err != nil {
		t.Fatal(err)
	}
	run("imported")
	if len(s.state.Outbox) != 4 || s.state.Outbox[3].Type != "request.imported" {
		t.Fatal("missing import event")
	}
	for path, want := range map[string]string{
		filepath.Join(library, "Movies", "Test (2026) {tmdb-123}", "Test (2026) {tmdb-123}.mkv"): "yyyy",
		filepath.Join(downloads, "private", "first.mkv"):                                         "aaaa",
		filepath.Join(downloads, "private", "second.mkv"):                                        "yyyy",
	} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatal("unexpected contents", err)
		}
	}
}

func TestTorrentVideoEpisodeScope(t *testing.T) {
	downloads := t.TempDir()
	s := &Service{roots: importRoots{remote: "/done", downloads: downloads}}
	j := fulfillmentJob{Selection: &acquisition.MovieSelection{}}
	r := contract.Request{Media: contract.Media{Kind: "series", SeasonNumber: 2, EpisodeNumber: 1}}
	file := acquisition.TransferFile{Status: "ambiguous", Directory: "/done"}
	for _, name := range []string{"Show.S02E02.mkv", "Show.S02E01.mkv", "Show.S02E01E02.mkv"} {
		if err := os.WriteFile(filepath.Join(downloads, name), []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		file.Videos = append(file.Videos, acquisition.TorrentVideo{Name: name, Path: name, Size: 4})
	}
	got := s.videoCandidates(t.Context(), r, j, file)
	if len(got) != 1 || got[0].option.Name != "Show.S02E01.mkv" {
		t.Fatal("wrong episode candidates")
	}
}
