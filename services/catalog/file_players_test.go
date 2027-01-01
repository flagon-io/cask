package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestSharedPlexPlayers(t *testing.T) {
	t.Setenv("CASK_PLEX_LIBRARY_ROOT", "/plex/media")
	var down atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-Plex-Token") != "fixture-key" {
			t.Error("unexpected Plex request")
		}
		if down.Load() {
			http.Error(w, "private", 503)
			return
		}
		switch r.URL.Path {
		case "/identity":
			w.Write([]byte(`{"MediaContainer":{"machineIdentifier":"cinema"}}`))
		case "/library/sections":
			w.Write([]byte(`{"MediaContainer":{"size":2,"Directory":[{"type":"movie","key":"1"},{"type":"show","key":"2"}]}}`))
		case "/library/sections/1/all":
			w.Write([]byte(`{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"41","title":"Film","type":"movie","Guid":[{"id":"tmdb://55"}],"Media":[{"Part":[{"file":"/plex/media/Movies/Film (2024)/Film.mkv"}]}]}]}}`))
		case "/library/sections/2/all":
			w.Write([]byte(`{"MediaContainer":{"size":1,"Metadata":[{"ratingKey":"42","title":"Test","type":"show","leafCount":2,"Guid":[{"id":"tmdb://56"}],"Location":[{"path":"/plex/media/TV/Test (2024)"}]}]}}`))
		case "/library/metadata/42/allLeaves":
			w.Write([]byte(`{"MediaContainer":{"size":2,"totalSize":2,"Metadata":[{"type":"episode","ratingKey":"91","parentIndex":1,"index":1},{"type":"episode","ratingKey":"93","parentIndex":1,"index":3}]}}`))
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	for _, file := range []string{"Movies/Film (2024)/Film.mkv", "TV/Test (2024)/Test.S01E01.mkv", "TV/Test (2024)/Test.S01E02.mkv"} {
		name := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.config = Config{Sources: []SourceConfig{{ID: "cinema", Kind: "plex", Name: "Cinema", APIKey: "fixture-key", URL: server.URL}}}
	s.WithLibrary(root)
	defer func() {
		if s.progressDB != nil {
			s.progressDB.Close()
		}
	}()
	data, err := s.inventory(t.Context())
	if err != nil || len(data.files) != 3 {
		t.Fatal(err, len(data.files))
	}
	b, _ := json.Marshal(data.items)
	if strings.Contains(string(b), "fixture-key") || strings.Contains(string(b), "/plex/media") {
		t.Fatal("shared path or token disclosed")
	}
	for _, record := range data.items {
		if record.SourceID == localID && (record.TMDBID != 0 || len(record.Players) != 1) {
			t.Fatal("expected playback-only match", record)
		}
	}
	view, err := s.seasonView(t.Context(), contract.SeasonLookup{TMDBID: 56, Season: 1, Episodes: []int{1, 2, 3, 4}})
	if err != nil || len(view.Items) != 4 {
		t.Fatal(err)
	}
	for i, m := range view.Items {
		if m.LocalPlayback != (i < 2) || (len(m.Players) == 1) != (i == 0 || i == 2) || (m.State == "on_server") != (i < 3) {
			t.Fatalf("incorrect episode %d: %+v", i+1, m)
		}
	}
	if !strings.HasSuffix(view.Items[2].Players[0].URL, "%2F93") {
		t.Fatal("expected exact Plex episode")
	}
	list, err := s.playlist(data.files, "alice", "series-56")
	if err != nil || len(list.Tracks) != 2 {
		t.Fatal("shared playback alias", err)
	}
	for _, v := range data.files {
		choices, err := s.filePlayers(t.Context(), data, v)
		if err != nil || len(choices.Unavailable) != 0 || (len(choices.Players) == 1) != (v.track.Episode != 2) {
			t.Fatal(choices, err)
		}
		down.Store(true)
		choices, err = s.filePlayers(t.Context(), data, v)
		if err != nil || len(choices.Players) != 0 || len(choices.Unavailable) != 1 || choices.Unavailable[0] != "Cinema" {
			t.Fatal("stale link during outage", choices, err)
		}
		down.Store(false)
	}
}

func TestSharedPlayerConflicts(t *testing.T) {
	t.Setenv("CASK_PLEX_LIBRARY_ROOT", "")
	for _, path := range []string{"/other/Movies/Film.mkv", "/media/Movies/../Movies/Film.mkv", "/media/Movies/Film.mkv"} {
		d := snapshot{items: []contract.Item{{ID: localID + ":film", SourceID: localID, Kind: "movie", TMDBID: 1}, {SourceID: "plex", Kind: "movie", TMDBID: 2, SharedPaths: []string{path}}}, files: map[string]*localVideo{"v": {titleID: "film", path: "Movies/Film.mkv"}}}
		if path != "/media/Movies/Film.mkv" {
			d.items[0].TMDBID = 0
		}
		linkSharedPlayers("/media", d)
		if d.items[0].PlaybackAlias != "" || d.files["v"].playerAlias != "" {
			t.Fatal("unsafe shared match")
		}
	}
}

func TestPlayerPreferences(t *testing.T) {
	file := filepath.Join(t.TempDir(), "connections.json")
	token := strings.Repeat("x", 32)
	call := func(user, body string, code int) string {
		t.Helper()
		s, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		method := "GET"
		if body != "" {
			method = "PUT"
		}
		req := httptest.NewRequest(method, "/v1/playback/player-preferences", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Cask-Subject", user)
		res := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(res, req)
		if s.progressDB != nil {
			s.progressDB.Close()
		}
		if res.Code != code {
			t.Fatal(res.Code, res.Body.String())
		}
		return res.Body.String()
	}
	call("", "", 403)
	call("one", `{"preferred":"plex","fallback":"plex"}`, 400)
	call("one", `{"preferred":"plex","fallback":"cask"}`, 200)
	if !strings.Contains(call("one", "", 200), `"preferred":"plex"`) || !strings.Contains(call("two", "", 200), `"preferred":"cask"`) {
		t.Fatal("wrong user preferences")
	}
}

func TestPlayerEpisodeAlongsideSonarr(t *testing.T) {
	manager := contract.Item{Kind: "series", SourceID: "a", TMDBID: 56}
	server := contract.Item{Kind: "series", SourceID: "b", TMDBID: 56, IndexedEpisodes: map[[2]int]bool{{1, 1}: true}}
	sources := map[string]contract.Source{"a": {Kind: "sonarr"}, "b": {Kind: "plex"}}
	for _, items := range [][]contract.Item{{manager, server}, {server, manager}} {
		for i, want := range []string{"on_server", "managed"} {
			q := contract.MediaIdentity{Kind: "series", TMDBID: 56, Season: 1, Episode: i + 1}
			if got := episodeState(snapshot{items: items}, q, sources); got != want {
				t.Fatalf("episode %d: got %q, want %q", i+1, got, want)
			}
		}
	}
}
