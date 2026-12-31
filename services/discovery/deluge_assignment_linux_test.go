package discovery

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeAssignmentRechecksApprovedEpisode(t *testing.T) {
	for _, kind := range []string{"manual", "title", "date", "whole series", "loose title", "loose folder", "loose numbered"} {
		t.Run(kind, func(t *testing.T) { testDelugeEpisodeRecheck(t, kind) })
	}
}

func testDelugeEpisodeRecheck(t *testing.T, kind string) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " unavailable")
		}
	}
	ctx := t.Context()
	dir, dst := t.TempDir(), t.TempDir()
	name := "The.Show.S02/blue.mkv"
	switch kind {
	case "title":
		name = "The Show (2019)/Season 02/01 - Return.mkv"
	case "date":
		name = "The.Show.S02/2020-01-02.mkv"
	case "loose title":
		name = "The.Show.2019.Return.mkv"
	case "loose numbered":
		name = "The Show (2019)/01 - Return.mkv"
	case "loose folder":
		name = "The Show (2019)/Return.mkv"
	case "whole series":
		name = "The.Show.2019.2020.01.02.1080p.mkv"
	}
	src := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(src), 0700); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", src).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	original, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	client, _ := ident.NewV7()
	hash := strings.Repeat("d", 40)
	pick := contract.DelugeTransfer{ClientID: client, TransferID: acquisition.ObservationID(client, hash)}
	lookup := acquisition.TransferLookup{ClientID: client, ClientBinding: testMovieRule().ClientBinding, ClientRevision: 1, Hash: hash}
	file := acquisition.TransferFile{Status: "ready", Directory: "/done", Path: name, Size: int64(len(original))}
	var providerID atomic.Int32
	providerID.Store(201)
	var managed, duplicate atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		send := json.NewEncoder(w).Encode
		switch r.URL.Path {
		case "/tv/42":
			fmt.Fprint(w, `{"id":42,"name":"The Show","first_air_date":"2019-03-01","number_of_seasons":2}`)
		case "/tv/42/season/1":
			if duplicate.Load() && strings.HasPrefix(kind, "loose") {
				fmt.Fprint(w, `{"season_number":1,"episodes":[{"id":101,"season_number":1,"episode_number":1,"name":"Return!","air_date":"2099-05-01"}]}`)
				return
			}
			date := "2019-03-01"
			if duplicate.Load() {
				date = "2020-01-02"
			}
			fmt.Fprintf(w, `{"season_number":1,"episodes":[{"id":101,"season_number":1,"episode_number":1,"name":"The Start","air_date":"%s"}]}`, date)
		case "/tv/42/season/2":
			if duplicate.Load() && kind == "date" {
				fmt.Fprint(w, `{"season_number":2,"episodes":[{"id":201,"season_number":2,"episode_number":1,"name":"Return","air_date":"2020-01-02"},{"id":208,"season_number":2,"episode_number":8,"name":"Later","air_date":"2020-01-02"}]}`)
				return
			}
			if duplicate.Load() && kind == "title" {
				fmt.Fprint(w, `{"season_number":2,"episodes":[{"id":201,"season_number":2,"episode_number":1,"name":"Return","air_date":"2020-01-02"},{"id":208,"season_number":2,"episode_number":8,"name":"RETURN!","air_date":"2099-01-01"}]}`)
				return
			}
			fmt.Fprintf(w, `{"season_number":2,"episodes":[{"id":%d,"season_number":2,"episode_number":1,"name":"Return","air_date":"2020-01-02"}]}`, providerID.Load())
		case "/v1/movie/existing-deluge":
			send(acquisition.DelugeSnapshot{Lookup: lookup, File: file, Filename: filepath.Base(name)})
		case "/v1/movie/completion":
			send(file)
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 || r.URL.Query().Get("fresh") != "true" {
				t.Error("expected a fresh ownership check")
				return
			}
			state := "no_match"
			if managed.Load() {
				state = "managed"
			}
			send(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: q.Items[0], State: state}}})
		default:
			t.Error("unexpected operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	s, err := Open("", srv.URL)
	if err != nil || s.SetEnvironmentToken("fixture") != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", dir, dst) != nil {
		t.Fatal("setup", err)
	}
	season := 2
	s.state.Requests = []contract.Request{{ID: strings.Repeat("a", 32), Status: "approved", Season: &season, Media: contract.Media{Kind: "series", TMDBID: 42, Title: "The Show", Year: "2019"}}}
	if kind == "whole series" || kind == "loose title" {
		s.state.Requests[0].Season = nil
	}
	review, err := s.reviewDeluge(ctx, contract.DelugeReview{ExistingTransfer: pick})
	in := contract.DelugeImportBatch{ExistingTransfer: pick}
	if kind != "manual" {
		titled := kind == "title" || strings.HasPrefix(kind, "loose")
		if err != nil || len(review.Options) != 1 || len(review.Assignments) != 0 ||
			titled && review.Options[0].EpisodeTitle != "Return" ||
			!titled && review.Options[0].AirDate != "2020-01-02" {
			t.Fatal(review, err)
		}
		opt := review.Options[0]
		in.Choices = []contract.DelugeImportChoice{{DelugeTarget: opt.DelugeTarget, Key: opt.Key}}
	} else {
		if err != nil || len(review.Options) != 0 || len(review.Assignments) != 1 {
			t.Fatal(review, err)
		}
		group := review.Assignments[0]
		opt := group.Targets[0]
		in.Choices = []contract.DelugeImportChoice{{DelugeTarget: opt.DelugeTarget, Key: group.Files[0].Key, Assignment: opt.Assignment}}
	}
	reject := func() {
		t.Helper()
		if _, err := s.queueDeluge(ctx, in); err == nil || len(s.state.Monitors) != 0 || len(s.state.Jobs) != 0 {
			t.Fatal("accepted unsafe assignment", err)
		}
	}
	reject()
	in.Confirm = true
	token := in.Choices[0].Assignment
	in.Choices[0].Assignment = strings.Repeat("0", 64)
	reject()
	in.Choices[0].Assignment = token
	providerID.Store(202)
	reject()
	providerID.Store(201)
	managed.Store(true)
	reject()
	managed.Store(false)
	if got, err := s.queueDeluge(ctx, in); err != nil || got.Count != 1 {
		t.Fatal(got, err)
	}
	if kind != "manual" {
		duplicate.Store(true)
	} else {
		providerID.Store(203)
	}
	if ok, err := s.importOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	job := s.state.Jobs[s.state.Monitors[0].ID]
	if job.Display.Status != "import_failed" || !strings.Contains(job.Display.Message, "assigned episode changed") {
		t.Fatal(job.Display)
	}
	if err := filepath.Walk(dst, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			t.Error("published after provider changed episode identity")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(src); err != nil || !bytes.Equal(data, original) {
		t.Fatal("modified original")
	}
}
