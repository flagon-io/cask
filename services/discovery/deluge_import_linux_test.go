package discovery

import (
	"encoding/json"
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

func TestExistingDelugeImport(t *testing.T) {
	t.Run("single", func(t *testing.T) { testExistingDelugeImport(t, false) })
	t.Run("movie set", func(t *testing.T) { testExistingDelugeImport(t, true) })
}

func testExistingDelugeImport(t *testing.T, split bool) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " unavailable")
		}
	}
	ctx := t.Context()
	dir, library, db := t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	client, _ := ident.NewV7()
	hash := strings.Repeat("d", 40)
	pick := contract.DelugeTransfer{ClientID: client, TransferID: acquisition.ObservationID(client, hash)}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	name := "Film.2023.1080p.WEB.mkv"
	const first = "Film.2023.1080p.WEB.CD1.mkv"
	if split {
		name = "Film.2023.1080p.WEB.CD2.mkv"
	}
	src := filepath.Join(dir, name)
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", src).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	original, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if split {
		if err := os.WriteFile(filepath.Join(dir, first), original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var conflict, changed, incomplete atomic.Bool
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer internal" || r.Method != "POST" {
			t.Error("missing internal authentication")
		}
		file := acquisition.TransferFile{Status: "ready", Directory: "/done", Path: name, Size: int64(len(original))}
		if split {
			files := []acquisition.TorrentVideo{{Name: name, Path: name, Size: file.Size}, {Name: first, Path: first, Size: file.Size}}
			if incomplete.Load() {
				files[0].Path = "Film.2023.1080p.WEB.CD3.mkv"
			}
			file = acquisition.TransferFile{Status: "ambiguous", Directory: "/done", Videos: files}
		}
		switch r.URL.Path {
		case "/v1/movie/existing-deluge":
			var got acquisition.ExistingTransfer
			if json.NewDecoder(r.Body).Decode(&got) != nil || got != pick {
				t.Error("unexpected transfer")
			}
			lookup := acquisition.TransferLookup{ClientID: client, ClientBinding: rule.ClientBinding, ClientRevision: 1, Hash: hash}
			if changed.Load() {
				lookup.ClientRevision++
			}
			json.NewEncoder(w).Encode(acquisition.DelugeSnapshot{File: file, Lookup: lookup, Filename: name})
		case "/v1/movie/completion":
			var got acquisition.TransferLookup
			if json.NewDecoder(r.Body).Decode(&got) != nil || got.Hash != hash || got.MovieTitle != "" || got.ClientRevision != 1 || got.ClientBinding != rule.ClientBinding {
				t.Error("unbound import")
			}
			json.NewEncoder(w).Encode(file)
		case "/v1/availability":
			if r.URL.Query().Get("fresh") != "true" {
				t.Error("stale review")
			}
			calls.Add(1)
			state := "no_match"
			if conflict.Load() {
				state = "managed"
			}
			json.NewEncoder(w).Encode(catalog.AvailabilityResult{Items: []catalog.AvailabilityMatch{{MediaIdentity: catalog.MediaIdentity{Kind: "movie", TMDBID: 12}, State: state}}})
		default:
			t.Error("unexpected operation", r.URL.Path)
		}
	}))
	defer srv.Close()
	open := func() *Service {
		s, err := Open(db, srv.URL)
		if err != nil || s.ConnectCatalog(srv.URL, "internal") != nil || s.ConnectAcquisition(srv.URL) != nil || s.ConfigureImports("/done", dir, library) != nil {
			t.Fatal("setup", err)
		}
		return s
	}
	s := open()
	rec := monitorRecord{Media: contract.Media{Kind: "movie", TMDBID: 12, Title: "Film", Year: "2023", ReleaseDate: "2023-01-01"}}
	t.Run("movie approval must still be unassigned and current", func(t *testing.T) {
		s := open()
		r := contract.Request{ID: strings.Repeat("a", 32), Media: rec.Media, Status: "pending", UpdatedAt: "2026-01-01T00:00:00Z"}
		s.state.Requests = []contract.Request{r}
		if res, err := s.reviewDeluge(ctx, contract.DelugeReview{ExistingTransfer: pick}); err != nil || len(res.Options) != 0 {
			t.Fatal("pending request offered", res, err)
		}
		s.state.Requests[0].Status = "approved"
		matches, err := s.reviewTransfer(ctx, pick, nil, nil, nil)
		if err != nil || len(matches) != 1 || !matches[0].option.ApprovedRequest {
			t.Fatal("approved request missing", err)
		}
		option := matches[0].option
		choices := []contract.DelugeImportChoice{{DelugeTarget: option.DelugeTarget, Key: option.Key}}
		reject := func() {
			t.Helper()
			if _, err := s.commitDeluge(ctx, matches, choices); err == nil || s.state.Jobs[r.ID].Selection != nil {
				t.Fatal("stale request claimed")
			}
		}
		s.state.Requests[0].Status = "declined"
		reject()
		s.state.Requests[0].Status = "approved"
		s.state.Requests[0].UpdatedAt = "2026-01-02T00:00:00Z"
		reject()
		if _, err := s.queueDeluge(ctx, contract.DelugeImportBatch{ExistingTransfer: pick, Choices: choices, Confirm: true}); err == nil {
			t.Fatal("review reused after reapproval")
		}
		s.state.Requests[0].UpdatedAt = r.UpdatedAt
		s.state.Jobs = map[string]fulfillmentJob{r.ID: {}}
		reject()
		delete(s.state.Jobs, r.ID)
		if _, err := appendMonitors(&s.state, []monitorRecord{rec}, monitorPolicy{Rule: *rule}); err != nil {
			t.Fatal(err)
		}
		reject()
	})
	if _, err := appendMonitors(&s.state, []monitorRecord{rec}, monitorPolicy{Rule: *rule}); err != nil {
		t.Fatal(err)
	}
	id := s.state.Monitors[0].ID
	review, err := s.reviewDeluge(ctx, contract.DelugeReview{ExistingTransfer: pick})
	if err != nil || len(review.Options) != 1 {
		t.Fatal(review, err)
	}
	v := review.Options[0]
	if v.Quality != "1080p" || v.ID != id || !split && v.Name != name || split && (len(v.Parts) != 2 || v.Parts[0] != first || v.Parts[1] != name || v.Size != 2*int64(len(original))) {
		t.Fatal(v)
	}
	in := contract.DelugeImportBatch{ExistingTransfer: pick, Choices: []contract.DelugeImportChoice{{DelugeTarget: v.DelugeTarget, Key: v.Key}}}
	reject := func() {
		t.Helper()
		if _, err := s.queueDeluge(ctx, in); err == nil || s.state.Jobs[id].Selection != nil {
			t.Fatal("unexpected enrollment", err)
		}
	}
	reject()
	in.Confirm = true
	if split {
		incomplete.Store(true)
		reject()
		incomplete.Store(false)
		held, err := s.reviewTransfer(ctx, pick, nil, nil, nil)
		if err != nil || len(held) != 1 {
			t.Fatal(err)
		}
		if _, ok := s.readMovieSet(ctx, contract.Request{Media: rec.Media}, held[0].file, true); ok {
			t.Fatal("watch accepted files without a declared total")
		}
		part := held[0].job.MovieSources[1]
		s.state.Jobs["competing"] = fulfillmentJob{ManualSource: &part}
		if _, err := s.commitDeluge(ctx, held, in.Choices); err == nil {
			t.Fatal("assigned second disc twice")
		}
		delete(s.state.Jobs, "competing")
	}
	changed.Store(true)
	reject()
	changed.Store(false)
	conflict.Store(true)
	reject()
	conflict.Store(false)
	in.Choices = append(in.Choices, in.Choices[0])
	reject()
	in.Choices = in.Choices[:1]
	in.Choices[0].Revision++
	reject()
	in.Choices[0].Revision--
	if got, err := s.queueDeluge(ctx, in); err != nil || got.Count != 1 {
		t.Fatal(got, err)
	}
	s = open()
	if _, err := s.queueDeluge(ctx, in); err == nil {
		t.Fatal("replayed approval")
	}
	// Preserve length and modification time while changing the approved bytes.
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	original[len(original)-1] ^= 1
	if err := os.WriteFile(src, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(src, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.importOne(ctx); !ok || err != nil {
		t.Fatal("worker", err)
	}
	s = open()
	if j := s.state.Jobs[id]; j.Display.Status != "import_failed" || j.Display.CanChooseVideo || !split && j.ManualSource == nil || split && (len(j.MovieSources) != 2 || !s.state.sourceAssigned(j.MovieSources[1])) || calls.Load() < 2 {
		t.Fatal(j.Display)
	}
	if files, err := os.ReadDir(library); err != nil || len(files) != 0 {
		t.Fatal("published changed video")
	}
	if data, err := os.ReadFile(src); err != nil || string(data) != string(original) {
		t.Fatal("modified original")
	}
}
