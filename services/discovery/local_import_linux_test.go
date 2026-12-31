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

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestLocalImportBatch(t *testing.T) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " required")
		}
	}
	ctx := t.Context()
	root, dst, db := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(root, intakeDir)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0700))
	src := filepath.Join(dir, "feature.mkv")
	if data, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", src).CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	original, err := os.ReadFile(src)
	must(err)
	series := filepath.Join(dir, "The.Show.S01E02.mkv")
	must(os.WriteFile(series, original, 0600))
	must(os.WriteFile(filepath.Join(root, "outside.mkv"), original, 0600))
	must(os.Symlink("../outside.mkv", filepath.Join(dir, "alias.mkv")))
	must(os.Symlink(dst, filepath.Join(dir, "other")))
	must(os.WriteFile(filepath.Join(dir, ".hidden.mkv"), original, 0600))
	must(os.WriteFile(filepath.Join(dir, "movie.sample.mkv"), original, 0600))
	var providerID, reads, claimAt atomic.Int32
	providerID.Store(102)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/12":
			fmt.Fprint(w, `{"id":12,"title":"Film","release_date":"2022-01-01"}`)
		case "/tv/42":
			fmt.Fprint(w, `{"id":42,"name":"The Show","first_air_date":"2020-01-01"}`)
		case "/tv/42/season/1":
			fmt.Fprintf(w, `{"season_number":1,"episodes":[{"id":%d,"name":"Arrival","season_number":1,"episode_number":2,"air_date":"2020-05-02"}]}`, providerID.Load())
		case "/tv/42/season/2":
			fmt.Fprintf(w, `{"season_number":2,"episodes":[
    {"id":203,"name":"Finale","season_number":2,"episode_number":3,"air_date":"2021-03-01"},
    {"id":201,"name":"First","season_number":2,"episode_number":1,"air_date":"2021-01-01"},
    {"id":%d,"name":"Middle","season_number":2,"episode_number":2,"air_date":"2021-02-01"}]}`, providerID.Load())
		case "/v1/availability":
			var q catalog.AvailabilityQuery
			if r.Header.Get("Authorization") != "Bearer internal" || json.NewDecoder(r.Body).Decode(&q) != nil || len(q.Items) != 1 && len(q.Items) != 3 || r.URL.Query().Get("fresh") != "true" {
				t.Error("missing ownership check")
				return
			}
			var matches catalog.AvailabilityResult
			claimed := reads.Add(1) == claimAt.Load()
			for i, id := range q.Items {
				if len(q.Items) == 3 && (id.Season != 2 || id.Episode != i+1) {
					t.Error("unexpected range", q.Items)
				}
				state := "no_match"
				if claimed && i == len(q.Items)/2 {
					state = "managed"
				}
				matches.Items = append(matches.Items, catalog.AvailabilityMatch{MediaIdentity: id, State: state})
			}
			json.NewEncoder(w).Encode(matches)
		case "/v1/availability/invalidate":
			fmt.Fprint(w, "{}")
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		t.Helper()
		s, err := Open(db, srv.URL)
		must(err)
		must(s.SetEnvironmentToken("test-token"))
		must(s.ConfigureImports("/done", root, dst))
		must(s.ConnectCatalog(srv.URL, "internal"))
		return s
	}
	s := open()
	files, err := s.localImportFiles(ctx)
	must(err)
	if len(files.Files) != 2 || files.Files[0].Episode != 2 || files.Files[0].Season != 1 || files.Files[1].Name != "feature.mkv" {
		t.Fatal("unsafe scan", files)
	}
	movie := contract.LocalImportChoice{SourceKey: files.Files[1].SourceKey, Kind: "movie", TMDBID: 12}
	episode := contract.LocalImportChoice{SourceKey: files.Files[0].SourceKey, Kind: "series", TMDBID: 42, Season: 1, Episode: 2}
	preview := func(choices ...contract.LocalImportChoice) contract.LocalImportWrite {
		t.Helper()
		in := contract.LocalImportSelection{Choices: choices}
		review, err := s.reviewLocalImports(ctx, in)
		must(err)
		data, _ := json.Marshal(review)
		if bytes.Contains(data, []byte(root)) || bytes.Contains(data, []byte(dst)) || len(review.Items) != len(choices) {
			t.Fatal("unexpected response")
		}
		return contract.LocalImportWrite{LocalImportSelection: in, ReviewKey: review.ReviewKey, Confirm: true}
	}
	wrong := episode
	wrong.Episode = 1
	for _, c := range [][]contract.LocalImportChoice{{wrong}, {movie, movie}} {
		if _, err := s.reviewLocalImports(ctx, contract.LocalImportSelection{Choices: c}); err == nil {
			t.Fatal("accepted conflicting assignment")
		}
	}
	write := preview(movie, episode)
	providerID.Store(103)
	if _, err := s.queueLocalImports(ctx, write); err == nil || len(s.state.LocalImports) != 0 {
		t.Fatal("changed episode or partial batch")
	}
	providerID.Store(102)
	must(os.Rename(series, series+".old"))
	must(os.WriteFile(series, original, 0600))
	if _, err := s.queueLocalImports(ctx, write); err == nil || len(s.state.LocalImports) != 0 {
		t.Fatal("stale file accepted")
	}
	files, err = s.localImportFiles(ctx)
	must(err)
	episode.SourceKey = files.Files[0].SourceKey
	write = preview(movie, episode)
	_, err = s.queueLocalImports(ctx, write)
	must(err)
	s = open()
	_, err = s.queueLocalImports(ctx, write)
	must(err)
	if len(s.state.LocalImports) != 2 {
		t.Fatal("replay duplicated jobs")
	}
	process := func() {
		t.Helper()
		ok, err := s.importLocal(ctx)
		must(err)
		if !ok {
			t.Fatal("expected job")
		}
		s = open()
	}
	// The manager claims the movie while the copy is staged.
	claimAt.Store(reads.Load() + 2)
	process()
	failed := s.state.LocalImports[0].Job
	if failed.Status != "failed" || failed.Message == "" {
		t.Fatal(failed)
	}
	if entries, err := os.ReadDir(filepath.Dir(filepath.Join(dst, failed.Destination))); err != nil || len(entries) > 0 {
		t.Fatal("left a staged copy", entries, err)
	}
	process()
	if s.state.LocalImports[1].Job.Status != "imported" {
		t.Fatal(s.state.LocalImports[1].Job)
	}
	if _, err := s.queueLocalImports(ctx, preview(movie)); err != nil {
		t.Fatal(err)
	}
	process()
	if len(s.state.LocalImports) != 3 || s.state.LocalImports[2].Job.Status != "imported" {
		t.Fatal("retry failed")
	}
	for _, item := range s.state.LocalImports[1:] {
		dest := filepath.Join(dst, item.Job.Destination)
		for _, file := range []string{dest, filepath.Join(root, item.Plan.Source.Path)} {
			data, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(data, original) {
				t.Fatal("video changed", err)
			}
		}
	}
	// Simulate a separate existing file even if a stale catalog says absent.
	must(os.Rename(src, src+".old"))
	must(os.WriteFile(src, original, 0600))
	files, err = s.localImportFiles(ctx)
	must(err)
	movie.SourceKey = files.Files[1].SourceKey
	retry := preview(movie)
	_, err = s.queueLocalImports(ctx, retry)
	must(err)
	process()
	if job := s.state.LocalImports[3].Job; job.Status != "failed" || !strings.Contains(job.Message, "already exists") {
		t.Fatal("destination overwritten", job)
	}
	// An administrator can identify an unlabelled cut explicitly. A source
	// change after confirmation or an interrupted write still requires review.
	movie.MovieEdition = "extended"
	_, err = s.queueLocalImports(ctx, preview(movie))
	must(err)
	must(os.Rename(src, src+".changed"))
	must(os.WriteFile(src, original, 0600))
	process()
	edition := s.state.LocalImports[4].Job
	if edition.Status != "failed" || !strings.Contains(edition.Destination, "{edition-Extended}") {
		t.Fatal("stale edition", edition)
	}
	if _, err := os.Stat(filepath.Join(dst, edition.Destination)); !os.IsNotExist(err) {
		t.Fatal("stale file published")
	}
	files, err = s.localImportFiles(ctx)
	must(err)
	movie.SourceKey = files.Files[1].SourceKey
	_, err = s.queueLocalImports(ctx, preview(movie))
	must(err)
	must(s.saveLocalStatus(5, "importing", ""))
	s = open()
	process()
	if s.state.LocalImports[5].Job.Status != "failed" {
		t.Fatal("interrupted import replayed")
	}
	_, err = s.queueLocalImports(ctx, preview(movie))
	must(err)
	process()
	if s.state.LocalImports[6].Job.Status != "imported" {
		t.Fatal("edition retry", s.localImportJobs().Items[0])
	}
	files, err = s.localImportFiles(ctx)
	must(err)
	if files.Files[0].LastStatus != "imported" || files.Files[1].LastStatus != "imported" {
		t.Fatal("lost import history")
	}

	// One physical copy must pass identity and ownership checks for every episode.
	providerID.Store(202)
	name := "The.Show.S02E01-E03.mkv"
	single := "The.Show.S02E02.mkv"
	for _, f := range []string{name, single} {
		must(os.WriteFile(filepath.Join(dir, f), original, 0600))
	}
	files, err = s.localImportFiles(ctx)
	must(err)
	var combined, middle contract.LocalImportChoice
	for _, f := range files.Files {
		c := contract.LocalImportChoice{SourceKey: f.SourceKey, Kind: "series", TMDBID: 42, Season: f.Season, Episode: f.Episode, EpisodeEnd: f.EpisodeEnd}
		switch f.Name {
		case name:
			combined = c
		case single:
			middle = c
		}
	}
	if combined.Episode != 1 || combined.EpisodeEnd != 3 || middle.Episode != 2 {
		t.Fatal("wrong range", combined, middle)
	}
	truncated, expanded := combined, middle
	truncated.EpisodeEnd = 0
	expanded.EpisodeEnd = 3
	for _, choices := range [][]contract.LocalImportChoice{{truncated}, {expanded}, {combined, middle}, {middle, combined}} {
		if _, err := s.reviewLocalImports(ctx, contract.LocalImportSelection{Choices: choices}); err == nil {
			t.Fatal("accepted overlap or modified range", choices)
		}
	}
	write = preview(combined)
	providerID.Store(999)
	if _, err := s.queueLocalImports(ctx, write); err == nil {
		t.Fatal("accepted changed middle episode")
	}
	providerID.Store(202)
	_, err = s.queueLocalImports(ctx, write)
	must(err)
	s = open()
	if _, err := s.reviewLocalImports(ctx, contract.LocalImportSelection{Choices: []contract.LocalImportChoice{middle}}); err == nil {
		t.Fatal("queue failed to reserve middle episode")
	}
	claimAt.Store(reads.Load() + 2)
	process()
	failed = s.state.LocalImports[7].Job
	if failed.Status != "failed" {
		t.Fatal("ignored ownership change", failed)
	}
	if _, err := os.Stat(filepath.Join(dst, failed.Destination)); !os.IsNotExist(err) {
		t.Fatal("published an overlapping range")
	}
	_, err = s.queueLocalImports(ctx, preview(combined))
	must(err)
	process()
	job := s.state.LocalImports[8].Job
	if job.Status != "imported" || job.EpisodeTitle != "E01 First / E02 Middle / E03 Finale" || !strings.HasSuffix(job.Destination, "S02E01-E03.mkv") {
		t.Fatal(job)
	}
	for _, file := range []string{filepath.Join(dst, job.Destination), filepath.Join(dir, name)} {
		data, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(data, original) {
			t.Fatal("combined video changed", err)
		}
	}
}
