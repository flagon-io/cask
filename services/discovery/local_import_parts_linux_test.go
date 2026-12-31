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
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestLocalMovieSetOrder(t *testing.T) {
	var parts []processing.Receipt
	for n := 12; n >= 1; n-- {
		parts = append(parts, processing.Receipt{Path: fmt.Sprintf("imports/Film.2020.CD%d.of.12.mkv", n), Inode: uint64(n), Size: 10, Sample: "data"})
	}
	ordered, ok := orderedDiscs(parts)
	if !ok || ordered[0].Inode != 1 || ordered[11].Inode != 12 {
		t.Fatal(ordered)
	}
	if _, ok := orderedDiscs(parts[1:]); ok {
		t.Fatal("missing disc")
	}
	for _, name := range []string{"Film.2020.CD2.of.12.mkv", "Film.2020.CD1.mkv", "Film.2020.CD1.of.11.mkv", "Film.2020.Disc1.of.12.mkv", "Elsewhere/Film.2020.CD1.of.12.mkv"} {
		bad := slices.Clone(ordered)
		bad[0].Path = "imports/" + name
		if _, ok := orderedDiscs(bad); ok {
			t.Fatal(name)
		}
	}
	ordered[0].Inode = ordered[1].Inode
	if _, ok := orderedDiscs(ordered); ok {
		t.Fatal("aliased discs")
	}
}

func TestLocalMovieSetCopy(t *testing.T) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " required")
		}
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root, dst, db := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	dir := filepath.Join(root, intakeDir)
	must(os.Mkdir(dir, 0700))
	first := filepath.Join(dir, "Film (2022) - Disc 1 of 2.mkv")
	last := filepath.Join(dir, "Film (2022) - Disc 2 of 2.mkv")
	if data, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", first).CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	original, err := os.ReadFile(first)
	must(err)
	var reads, claim atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/movie/12":
			fmt.Fprint(w, `{"id":12,"title":"Film","release_date":"2022-01-01"}`)
		case "/v1/availability":
			var query catalog.AvailabilityQuery
			if r.Header.Get("Authorization") != "Bearer internal" || r.URL.Query().Get("fresh") != "true" || json.NewDecoder(r.Body).Decode(&query) != nil || len(query.Items) != 1 {
				t.Error("missing fresh owner check")
				return
			}
			status := "no_match"
			if reads.Add(1) == claim.Load() {
				status = "managed"
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: query.Items[0], State: status}}})
		case "/v1/availability/invalidate":
			fmt.Fprint(w, "{}")
		default:
			t.Error("unexpected call", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		must(err)
		must(s.SetEnvironmentToken("test-token"))
		must(s.ConfigureImports("/done", root, dst))
		must(s.ConnectCatalog(srv.URL, "internal"))
		return s
	}
	s := open()
	scan := func() contract.LocalImportSource {
		files, err := s.localImportFiles(ctx)
		must(err)
		if len(files.Files) != 1 {
			t.Fatal(files)
		}
		return files.Files[0]
	}
	selection := func(f contract.LocalImportSource) contract.LocalImportSelection {
		return contract.LocalImportSelection{Choices: []contract.LocalImportChoice{{Kind: "movie", TMDBID: 12, SourceKey: f.SourceKey, PartCount: len(f.Parts)}}}
	}
	if row := scan(); !strings.Contains(row.Problem, "Missing disc 2 of 2") {
		t.Fatal(row)
	}
	if _, err := s.reviewLocalImports(ctx, selection(scan())); err == nil {
		t.Fatal("accepted incomplete movie")
	}
	must(os.WriteFile(last, original, 0600))
	review := func() contract.LocalImportWrite {
		row := scan()
		if !slices.Equal(row.Parts, []string{filepath.Base(first), filepath.Base(last)}) || row.Size != int64(len(original)*2) {
			t.Fatal(row)
		}
		in := selection(row)
		preview, err := s.reviewLocalImports(ctx, in)
		must(err)
		if len(preview.Items) != 1 || len(preview.Items[0].Parts) != 2 || !strings.HasSuffix(preview.Items[0].Parts[1].Destination, "Disc 2 of 2.mkv") {
			t.Fatal(preview)
		}
		return contract.LocalImportWrite{LocalImportSelection: in, Confirm: true, ReviewKey: preview.ReviewKey}
	}
	write := review()
	must(os.Rename(last, last+".old"))
	must(os.WriteFile(last, original, 0600))
	if _, err := s.queueLocalImports(ctx, write); err == nil {
		t.Fatal("accepted replaced disc")
	}
	queue := func() {
		write := review()
		_, err := s.queueLocalImports(ctx, write)
		must(err)
		s = open()
		_, err = s.queueLocalImports(ctx, write)
		must(err)
	}
	process := func(status string) contract.LocalImportJob {
		processed, err := s.importLocal(ctx)
		must(err)
		s = open()
		job := s.localImportJobs().Items[0]
		if !processed || job.Status != status {
			t.Fatal(job)
		}
		if status == "failed" {
			if _, err = os.Stat(filepath.Join(dst, job.Destination)); !os.IsNotExist(err) {
				t.Fatal("partial set visible")
			}
		}
		return job
	}
	queue()
	if !s.state.sourceAssigned(s.state.LocalImports[0].Plan.Parts[1]) {
		t.Fatal("last part not reserved")
	}
	must(os.Rename(last, last+".missing"))
	process("failed")
	must(os.Rename(last+".missing", last))
	queue()
	claim.Store(reads.Load() + 2)
	process("failed")
	if entries, err := os.ReadDir(filepath.Join(dst, "Movies")); err != nil || len(entries) != 0 {
		t.Fatal("staging leak", entries, err)
	}
	queue()
	job := process("imported")
	if len(s.state.LocalImports) != 3 || scan().LastStatus != "imported" {
		t.Fatal("incorrect history after restart")
	}
	for _, p := range job.Parts {
		for _, file := range []string{filepath.Join(dir, p.Name), filepath.Join(dst, p.Destination)} {
			data, err := os.ReadFile(file)
			if err != nil || !bytes.Equal(data, original) {
				t.Fatal("file changed", err)
			}
		}
	}
}
