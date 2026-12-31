package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeFollow(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " required")
		}
	}
	ctx := t.Context()
	downloads, library, db := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	name := "Film.2023.1080p.WEB.mkv"
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", filepath.Join(downloads, name)).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	info, err := os.Stat(filepath.Join(downloads, name))
	if err != nil {
		t.Fatal(err)
	}
	movieSet := func(withTotal bool) acquisition.TransferFile {
		f := acquisition.TransferFile{Directory: "/done", Status: "ambiguous"}
		bytes, err := os.ReadFile(filepath.Join(downloads, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"2", "1"} {
			stem := "Film.2023.1080p.WEB.Disc." + n
			if withTotal {
				stem += ".of.2"
			}
			file := stem + ".mkv"
			if err := os.WriteFile(filepath.Join(downloads, file), bytes, 0600); err != nil {
				t.Fatal(err)
			}
			f.Videos = append(f.Videos, acquisition.TorrentVideo{Name: file, Path: file, Size: info.Size()})
		}
		return f
	}
	complete, unknown := movieSet(true), movieSet(false)
	client, _ := ident.NewV7()
	binding := strings.Repeat("a", 64)
	id := strings.Repeat("b", 32)
	title := contract.Media{Kind: "movie", TMDBID: 12, Title: "Film", Year: "2023", ReleaseDate: "2023-01-01"}
	source := func(h string) acquisition.DelugeSource {
		hash := strings.Repeat(h, 40)
		return acquisition.DelugeSource{
			ExistingTransfer: acquisition.ExistingTransfer{ClientID: client, TransferID: acquisition.ObservationID(client, hash)},
			Snapshot:         acquisition.DelugeSnapshot{Lookup: acquisition.TransferLookup{ClientID: client, ClientBinding: binding, ClientRevision: 1, Hash: hash}, Filename: name, File: acquisition.TransferFile{Status: "ready", Directory: "/done", Path: name, Size: info.Size()}},
		}
	}
	// Each continuation must be checked, even beyond the old ten-page
	// limit. Only the first and last transfer identify the requested year.
	var pages []acquisition.DelugeSource
	for _, digit := range "0123456789ab" {
		pages = append(pages, source(string(digit)))
	}
	slices.SortFunc(pages, func(a, b acquisition.DelugeSource) int { return strings.Compare(a.TransferID, b.TransferID) })
	for i := 1; i < len(pages)-1; i++ {
		pages[i].Snapshot.File.Path = "Film.2021.webm"
		pages[i].Snapshot.Filename = "Film.2021.webm"
	}
	var reads atomic.Int32
	var mode atomic.Value
	mode.Store("offline")
	inspecting, resume := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer internal" {
			t.Error("missing internal auth")
		}
		switch r.URL.Path {
		case "/v1/movie/endpoints":
			json.NewEncoder(w).Encode(acquisition.MovieEndpoints{DelugeQueues: []acquisition.MovieEndpoint{{Name: "Queue", Binding: binding}}})
		case "/v1/movie/deluge-scan":
			var in acquisition.DelugeScan
			if json.NewDecoder(r.Body).Decode(&in) != nil || !in.Watch || len(in.Titles) != 1 || len(in.Titles[binding]) != 1 || in.Titles[binding][0] != "film" || len(in.RequestTitles)+len(in.Selected) != 0 {
				t.Error("widened scope")
			}
			n := reads.Add(1)
			p := acquisition.DelugePage{Observed: 1, QueueKey: strings.Repeat("0", 64), Sources: []acquisition.DelugeSource{source("f")}}
			switch mode.Load() {
			case "offline":
				p.Observed = 0
			case "truncated":
				p.Truncated = true
			case "skipped":
				p.Skipped = 1
			case "changed":
				if n == 2 {
					p.Sources[0] = source("d")
				}
			case "set and single", "no total", "missing after scan":
				other := source("d")
				other.Snapshot.File = complete
				if mode.Load() == "no total" {
					other.Snapshot.File = unknown
				}
				if mode.Load() == "missing after scan" {
					p.Sources = nil
					if n == 2 {
						other.Snapshot.File = unknown
					}
				}
				p.Sources = append(p.Sources, other)
			case "changed page":
				if in.After == "" {
					p.Next = p.Sources[0].TransferID
				} else {
					p.QueueKey = strings.Repeat("1", 64)
					p.Sources = nil
				}
			case "duplicate":
				i := int(n) - 1
				if i >= len(pages) || i > 0 && in.After != pages[i-1].TransferID {
					t.Error("invalid continuation")
					http.Error(w, "cursor", 409)
					return
				}
				p.Sources = pages[i : i+1]
				if i+1 < len(pages) {
					p.Next = pages[i].TransferID
				}
			case "stop":
				if n == 2 {
					close(inspecting)
					<-resume
				}
			}
			json.NewEncoder(w).Encode(p)
		case "/v1/availability":
			if r.URL.Query().Get("fresh") != "true" {
				t.Error("cached availability")
			}
			state := "no_match"
			if mode.Load() == "owned" {
				state = "managed"
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 12}, State: state}}})
		default:
			t.Error("unexpected upstream operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", downloads, library) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	s.state.Requests = []contract.Request{{ID: id, Media: title, Status: "pending", UpdatedAt: "2026-01-01T00:00:00Z"}}
	start := contract.DelugeFollowWrite{RequestID: id, Action: "start", Binding: binding}
	if _, err := s.configureDelugeFollow(ctx, start); err == nil {
		t.Fatal("watched pending request")
	}
	s.state.Requests[0].Status = "approved"
	if _, err := s.configureDelugeFollow(ctx, start); err != nil {
		t.Fatal(err)
	}
	s = open()
	now := time.Now().UTC()
	for _, m := range []string{"offline", "truncated", "skipped", "duplicate", "owned", "changed", "set and single", "no total", "missing after scan", "changed page"} {
		reads.Store(0)
		mode.Store(m)
		if err := s.checkDelugeFollow(ctx, now); err != nil || reads.Load() == 0 || len(s.state.Jobs) != 0 || s.state.DelugeFollows[id].Message == "" {
			t.Fatal(m, reads.Load(), err)
		}
		n := reads.Load()
		if m == "duplicate" && (int(n) != len(pages) || !strings.Contains(s.state.DelugeFollows[id].Message, "Multiple copies")) {
			t.Fatal("missed later duplicate", n, s.state.DelugeFollows[id].Message)
		}
		if err := s.checkDelugeFollow(ctx, now.Add(time.Minute)); err != nil || reads.Load() != n {
			t.Fatal("retried before deadline", m)
		}
		now = now.Add(16 * time.Minute)
	}
	reads.Store(0)
	mode.Store("stop")
	finished := make(chan error, 1)
	go func() { finished <- s.checkDelugeFollow(ctx, now) }()
	select {
	case <-inspecting:
	case err := <-finished:
		t.Fatal("verification skipped", err)
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("verification timeout")
	}
	stopped, stopErr := s.configureDelugeFollow(ctx, contract.DelugeFollowWrite{Action: "stop", RequestID: id, Revision: 1})
	close(resume)
	if err := <-finished; err != nil || stopErr != nil || len(s.state.Jobs) != 0 || s.state.DelugeFollows[id].Binding != "" {
		t.Fatal("import after stop", err, stopErr)
	}
	if _, err := s.configureDelugeFollow(ctx, start); err == nil {
		t.Fatal("stale start")
	}
	start.Revision = stopped.Revision
	if _, err := s.configureDelugeFollow(ctx, start); err != nil {
		t.Fatal(err)
	}
	reads.Store(0)
	mode.Store("success")
	if err := s.checkDelugeFollow(ctx, now); err != nil {
		t.Fatal(err)
	}
	s = open()
	job := s.state.Jobs[id]
	if job.Display.Status != "waiting" || !job.AutoCopy || job.ManualSource == nil || job.ClientBinding != binding || job.Hash != strings.Repeat("f", 40) || s.state.DelugeFollows[id].Binding != "" || reads.Load() != 2 {
		t.Fatal("missing verified import", job.Display, reads.Load())
	}
	if err := s.checkDelugeFollow(ctx, now.Add(time.Hour)); err != nil || reads.Load() != 2 {
		t.Fatal("repeated import", err)
	}
}

func TestDelugeWatchContinuesAfterRestart(t *testing.T) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " required")
		}
	}
	ctx := t.Context()
	downloads, library, db := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	base := filepath.Join(downloads, "source.mkv")
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", base).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := ident.NewV7()
	binding, hash, id := testMovieRule().ClientBinding, strings.Repeat("b", 40), strings.Repeat("c", 32)
	var episodes []any
	file := acquisition.TransferFile{Status: "ambiguous", Directory: "/done"}
	for n := 1; n <= 14; n++ {
		name := fmt.Sprintf("The.Show.S02E%02d.mkv", n)
		if err := os.WriteFile(filepath.Join(downloads, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		file.Videos = append(file.Videos, acquisition.TorrentVideo{Path: name, Name: name, Size: int64(len(data))})
		episodes = append(episodes, map[string]any{"id": 200 + n, "season_number": 2, "episode_number": n, "air_date": "2020-01-01"})
	}
	row := acquisition.DelugeSource{
		ExistingTransfer: acquisition.ExistingTransfer{ClientID: client, TransferID: acquisition.ObservationID(client, hash)},
		Snapshot:         acquisition.DelugeSnapshot{Lookup: acquisition.TransferLookup{ClientID: client, ClientBinding: binding, ClientRevision: 1, Hash: hash, SelectedDeluge: true}, File: file},
	}
	var reads atomic.Int32
	var claimed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42/season/2":
			send(map[string]any{"season_number": 2, "episodes": episodes})
		case "/v1/movie/deluge-scan":
			reads.Add(1)
			send(acquisition.DelugePage{Observed: 1, QueueKey: strings.Repeat("0", 64), Sources: []acquisition.DelugeSource{row}})
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("missing fresh ownership check")
				return
			}
			state := "no_match"
			if claimed.Load() && q.Items[0].Episode == 14 {
				state = "managed"
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: state}}})
		default:
			t.Error("unexpected operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", downloads, library) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	now := time.Now().UTC()
	s.state.Requests = []contract.Request{{ID: id, Status: "approved", UpdatedAt: now.Format(time.RFC3339Nano), Media: contract.Media{Kind: "series", TMDBID: 42, Title: "The Show", Year: "2019"}}}
	s.state.setDelugeFollow(id, contract.DelugeFollow{Binding: binding, Client: "Queue", Revision: 1, NextCheck: now.Format(time.RFC3339Nano)})
	if err := s.checkDelugeFollow(ctx, now); err != nil {
		t.Fatal(err)
	}
	s = open()
	deadline := func() time.Time {
		t.Helper()
		d, err := time.Parse(time.RFC3339Nano, s.state.DelugeFollows[id].NextCheck)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	due := deadline()
	if len(s.state.Monitors) != 12 || reads.Load() != 2 || due.Sub(now) < 15*time.Second || due.Sub(now) > 90*time.Second {
		t.Fatal("first batch", len(s.state.Monitors), reads.Load(), s.state.DelugeFollows[id])
	}
	if err := s.checkDelugeFollow(ctx, due.Add(-time.Nanosecond)); err != nil || reads.Load() != 2 {
		t.Fatal("early continuation", err)
	}
	claimed.Store(true)
	if err := s.checkDelugeFollow(ctx, due); err != nil {
		t.Fatal(err)
	}
	s = open()
	if len(s.state.Monitors) != 13 || reads.Load() != 4 || deadline().Sub(due) < 15*time.Minute {
		t.Fatal("second batch", len(s.state.Monitors), reads.Load(), s.state.DelugeFollows[id])
	}
	seen := map[int]bool{}
	for _, m := range s.state.Monitors {
		n := m.Media.EpisodeNumber
		if n < 1 || n > 13 || seen[n] {
			t.Fatal("repeated or newly claimed episode", n)
		}
		seen[n] = true
	}
}
