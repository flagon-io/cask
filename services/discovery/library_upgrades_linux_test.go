package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestLibraryMovieEnrollment(t *testing.T) {
	for _, command := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Skip(command + " unavailable")
		}
	}
	ctx := t.Context()
	db, library, downloads := filepath.Join(t.TempDir(), "state.json"), t.TempDir(), t.TempDir()
	folders := []string{"First (2023) {tmdb-1}", "Second (2023) {tmdb-2}"}
	files := []string{"First (2023).mkv", "Second (2023) [Bluray-1080p][x264]-Group.mkv"}
	var picks []contract.LibraryMovie
	for i, folder := range folders {
		files[i] = filepath.Join("Movies", folder, files[i])
		path := filepath.Join(library, files[i])
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+[]string{"1280x720", "1920x1080"}[i]+":rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", path)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s %v", b, err)
		}
		picks = append(picks, contract.LibraryMovie{ItemID: catalog.LibraryItemID("movie", "Movies", folder), TMDBID: i + 1})
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.ScoreRepack = 20
	var managed, changed, deluge atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/1":
			w.Write([]byte(`{"id":1,"title":"First","release_date":"2023-01-01"}`))
		case "/movie/2":
			w.Write([]byte(`{"id":2,"title":"Second","release_date":"2023-02-01"}`))
		case "/v1/movie/endpoints":
			endpoints := acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}}
			if deluge.Load() {
				endpoints.DelugeQueues = endpoints.Clients
			}
			json.NewEncoder(w).Encode(endpoints)
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") != "true" || json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 2 {
				t.Error("expected a fresh batch")
				return
			}
			var out catalog.AvailabilityResult
			for i, item := range q.Items {
				fi, err := os.Stat(filepath.Join(library, files[i]))
				if err != nil {
					t.Error(err)
					return
				}
				st := fi.Sys().(*syscall.Stat_t)
				key := catalog.MovieFileKey(files[i], uint64(st.Dev), st.Ino, fi.Size(), fi.ModTime().UnixNano())
				match := catalog.AvailabilityMatch{MediaIdentity: item, State: "upgrade_clear", LocalMovieID: picks[i].ItemID, LocalMovieKey: key}
				if i == 1 && managed.Load() {
					match.State = "managed"
				}
				if i == 1 && changed.Load() {
					match.LocalMovieKey = ""
				}
				out.Items = append(out.Items, match)
			}
			json.NewEncoder(w).Encode(out)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConfigureImports("/downloads", downloads, library) != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup")
		}
		return s
	}
	s := open()
	if _, err := s.inspectLibraryVideos(ctx, []contract.LibraryMovie{picks[0], picks[0]}); err == nil {
		t.Fatal("duplicate accepted")
	}
	review, err := s.inspectLibraryVideos(ctx, picks)
	if err != nil || len(review.report.Items) != 2 || len(s.state.Jobs) != 0 {
		t.Fatal(err, review.report)
	}
	in := contract.LibraryUpgradeBatch{Rule: *rule}
	for i, v := range review.report.Items {
		if v.File == nil || v.Problem != "" {
			t.Fatal(v)
		}
		in.Targets = append(in.Targets, contract.LibraryUpgradeChoice{LibraryMovie: picks[i], VersionID: v.File.ID, Target: []string{"1080p", "2160p"}[i]})
	}
	reject := func() {
		t.Helper()
		if _, err := s.adoptLibraryVideos(ctx, in); err == nil || len(s.state.Jobs) != 0 || len(s.state.Monitors) != 0 {
			t.Fatal("partial adoption", err)
		}
	}
	reject()
	in.Confirm = true
	if review.report.Items[0].File.ReplacementStem != "" || review.report.Items[1].File.ReplacementStem != "Second (2023)" {
		t.Fatal("review must identify the one changing basename")
	}
	reject()
	in.Targets[1].ReplacementStem = "Another (2023)"
	reject()
	in.Targets[1].ReplacementStem = review.report.Items[1].File.ReplacementStem
	if review.report.Items[1].File.SourceLabel != "Bluray" || review.report.Items[0].File.SourceLabel != "" {
		t.Fatal("wrong release suffix")
	}
	// Never accept a conflicting origin or silently guess the unlabelled file.
	plain := in
	in.Targets = append([]contract.LibraryUpgradeChoice{}, in.Targets...)
	in.Rule.QualityTiers = []string{"Remux-1080p", "Bluray-1080p", "HDTV-1080p", "HDTV-720p"}
	in.Rule.Quality, in.Rule.Fallback, in.Rule.LastChoice = "1080p", "720p", ""
	for i := range in.Targets {
		in.Targets[i].Target = "source_order"
	}
	in.Targets[1].InstalledSource = "Bluray"
	reject()
	in.Targets[0].InstalledSource = "HDTV"
	in.Targets[1].InstalledSource = "HDTV"
	reject()
	in.Targets[1].InstalledSource = "Bluray"
	in.Rule.QualityCutoff = 2
	reject()
	in.Rule.QualityCutoff = 1
	if result, err := s.adoptLibraryVideos(ctx, in); err != nil || result.Count != 2 {
		t.Fatal("source enrollment", result, err)
	}
	s = open()
	for _, record := range s.state.Monitors {
		j := s.state.Jobs[record.ID]
		if j.Installed.Tier != []int{4, 2}[record.Media.TMDBID-1] || !j.improvesRelease("1080p", 1, 0) || j.improvesRelease(j.Installed.Quality, j.Installed.Tier, 500) {
			t.Fatal("wrong installed source")
		}
	}
	db = filepath.Join(t.TempDir(), "resolution.json")
	s = open()
	in = plain
	managed.Store(true)
	reject()
	managed.Store(false)
	changed.Store(true)
	reject()
	changed.Store(false)
	in.Targets[1].UpgradeScore = 21
	reject()
	in.Targets[1].UpgradeScore = 20
	in.Targets[1].Target = "1080p"
	reject()
	in.Targets[1].Target = "2160p"
	in.Targets[1].VersionID = in.Targets[0].VersionID
	reject()
	in.Targets[1].VersionID = review.report.Items[1].File.ID
	if result, err := s.adoptLibraryVideos(ctx, in); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s = open()
	if _, err := s.adoptLibraryVideos(ctx, in); err == nil || len(s.state.Jobs) != 2 || len(s.state.Monitors) != 2 {
		t.Fatal("replay", err)
	}
	for _, record := range s.state.Monitors {
		j := s.state.Jobs[record.ID]
		i := record.Media.TMDBID - 1
		if !j.Adopted || !j.Upgrade || j.Display.Status != "monitoring" || j.Installed == nil || !j.Installed.File.Matches(library) || j.UpgradeScore != in.Targets[i].UpgradeScore || j.Rule.Quality != in.Targets[i].Target || j.Rule.Fallback != review.report.Items[i].File.Quality || j.Selection != nil {
			t.Fatal("invalid monitor", record, j.Display)
		}
	}
	db = filepath.Join(t.TempDir(), "recovery.json")
	s = open()
	in.Targets[0].Target = "recover"
	reject() // A writable torrent client alone is insufficient.
	deluge.Store(true)
	in.Targets[0].UpgradeScore = 20
	reject()
	in.Targets[0].UpgradeScore = 0
	in.Targets[1].Target, in.Targets[1].UpgradeScore = "recover", 0
	in.Targets[1].ReplacementStem = "Another (2023)"
	reject()
	in.Targets[1].ReplacementStem = review.report.Items[1].File.ReplacementStem
	in.Targets[1].Target = "2160p"
	if result, err := s.adoptLibraryVideos(ctx, in); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s = open()
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if m.Media.TMDBID == 1 {
			if !j.recoveryOnly() || !j.checkableFile() || j.Rule.Quality != "720p" || j.Rule.Fallback != "" || j.Upgrade || j.canRestore() || j.canReacquire() || j.Published.Library.VerifiedFolder(library) != j.Published.MovieFolderInode {
				t.Fatal("lost reviewed baseline", j.Display)
			}
		} else if !j.Upgrade || j.Rule.Quality != "2160p" || j.recoveryOnly() {
			t.Fatal("mixed targets changed the upgrade", j.Display)
		}
	}
}

func TestLibrarySeriesEnrollment(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	ctx := t.Context()
	db, library, downloads := filepath.Join(t.TempDir(), "state.json"), t.TempDir(), t.TempDir()
	folder := "Show (2024)"
	id := catalog.LibraryItemID("series", "TV", folder)
	var picks []contract.LibraryMovie
	for i, code := range []string{"S01E03-E04", "S01E01"} {
		relative := filepath.Join("TV", folder, "Season 01", "Show - "+code+".mkv")
		file := filepath.Join(library, relative)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", file)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s %v", b, err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		picks = append(picks, contract.LibraryMovie{ItemID: id, TMDBID: 22, TrackID: catalog.PlaybackFileID(relative, info.Size(), info.ModTime().UnixNano()), Season: 1, Episode: []int{3, 1}[i], EpisodeEnd: []int{4, 0}[i]})
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	var changed, conflict, unlinked atomic.Bool
	var seasons atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/22":
			w.Write([]byte(`{"id":22,"name":"Show","first_air_date":"2024-01-01","number_of_seasons":1}`))
		case "/tv/22/season/1":
			seasons.Add(1)
			episodes := []map[string]any{}
			for n := 1; n <= 4; n++ {
				provider := 100 + n
				if n == 4 && changed.Load() {
					provider = 999
				}
				episodes = append(episodes, map[string]any{"season_number": 1, "episode_number": n, "id": provider, "name": "Show", "air_date": "2024-02-01"})
			}
			json.NewEncoder(w).Encode(map[string]any{"season_number": 1, "episodes": episodes})
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{{Binding: rule.SourceBinding}}, Clients: []acquisition.MovieEndpoint{{Binding: rule.ClientBinding}}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") != "true" || json.NewDecoder(r.Body).Decode(&q) != nil {
				t.Error("expected fresh upgrade query")
				return
			}
			var out catalog.AvailabilityResult
			for _, v := range q.Items {
				match := catalog.AvailabilityMatch{MediaIdentity: v, State: "upgrade_clear", LocalSeriesID: id, LinkedSeriesID: id}
				if v.Episode == 4 {
					if conflict.Load() {
						match.State = "managed"
					}
					if unlinked.Load() {
						match.LinkedSeriesID = ""
					}
				}
				out.Items = append(out.Items, match)
			}
			json.NewEncoder(w).Encode(out)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConfigureImports("/downloads", downloads, library) != nil || s.ConnectCatalog(srv.URL, "test") != nil || s.ConnectAcquisition(srv.URL) != nil || s.SetEnvironmentToken("test") != nil {
			t.Fatal("setup")
		}
		return s
	}
	s := open()
	overlap := picks[1]
	overlap.Episode = 4
	if _, err := s.inspectLibraryVideos(ctx, []contract.LibraryMovie{picks[0], overlap}); err == nil {
		t.Fatal("accepted overlap")
	}
	review, err := s.inspectLibraryVideos(ctx, picks)
	if err != nil || len(review.report.Items) != 2 || seasons.Load() != 1 {
		t.Fatal(err, seasons.Load())
	}
	in := contract.LibraryUpgradeBatch{Confirm: true, Rule: *rule}
	for i, row := range review.report.Items {
		if row.File == nil || row.Problem != "" || !row.File.LinkedSeries {
			t.Fatal(row)
		}
		in.Targets = append(in.Targets, contract.LibraryUpgradeChoice{LibraryMovie: picks[i], VersionID: row.File.ID, Target: []string{"1080p", "2160p_via_1080p"}[i]})
	}
	reject := func() {
		t.Helper()
		if _, err := s.adoptLibraryVideos(ctx, in); err == nil || len(s.state.Jobs) != 0 || len(s.state.Monitors) != 0 {
			t.Fatal("partial series enrollment", err)
		}
	}
	for _, flag := range []*atomic.Bool{&conflict, &unlinked, &changed} {
		flag.Store(true)
		reject()
		flag.Store(false)
	}
	in.Targets[0].TrackID, in.Targets[1].TrackID = picks[1].TrackID, picks[0].TrackID
	reject()
	in.Targets[0].TrackID, in.Targets[1].TrackID = picks[0].TrackID, picks[1].TrackID
	if result, err := s.adoptLibraryVideos(ctx, in); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s = open()
	if len(s.state.Monitors) != 2 {
		t.Fatal("missing monitors")
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if j.LinkedSeriesID != id || !j.Adopted || !j.Upgrade || j.Display.Status != "monitoring" || j.Installed == nil || !j.Installed.File.Matches(library) {
			t.Fatal(m, j.Display)
		}
		switch m.Media.EpisodeNumber {
		case 1:
			if m.Media.EpisodeEnd != 0 || j.Rule.Quality != "2160p" || j.Rule.Fallback != "1080p" {
				t.Fatal("single video lost target")
			}
		case 3:
			if m.Media.EpisodeEnd != 4 || j.Rule.Quality != "1080p" {
				t.Fatal("combined video lost target")
			}
		default:
			t.Fatal("enrolled unselected episode")
		}
	}
	if _, err := s.adoptLibraryVideos(ctx, in); err == nil {
		t.Fatal("replayed enrollment")
	}
	db = filepath.Join(t.TempDir(), "sources.json")
	s = open()
	in.Rule.Quality, in.Rule.Fallback, in.Rule.LastChoice = "720p", "", ""
	in.Rule.QualityTiers = []string{"WEBDL-720p,WEBRip-720p", "HDTV-720p"}
	for i := range in.Targets {
		in.Targets[i].Target = "source_order"
		in.Targets[i].InstalledSource = "HDTV"
	}
	if result, err := s.adoptLibraryVideos(ctx, in); err != nil || result.Count != 2 {
		t.Fatal("episode source enrollment", result, err)
	}
	s = open()
	for _, j := range s.state.Jobs {
		if j.Installed.Tier != 2 || !j.improvesRelease("720p", 1, 0) || j.improvesRelease("720p", 2, 100) {
			t.Fatal("episode group changed")
		}
	}
}
