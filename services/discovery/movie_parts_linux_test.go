package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestReviewMovieParts(t *testing.T) {
	root := t.TempDir()
	s := new(Service)
	if err := s.ConfigureImports("/remote", root, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	j, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
	if err != nil {
		t.Fatal(err)
	}
	j.Selection = &acquisition.MovieSelection{Quality: "1080p", ClientID: "client", ClientRevision: 1}
	j.Display.Native, j.Hash, j.ImportMode = true, strings.Repeat("a", 40), "copy"
	r := contract.Request{Media: contract.Media{Title: "Film", Kind: "movie", Year: "2024", TMDBID: 42}}
	skipped := false
	choice := func(names ...string) []videoCandidate {
		t.Helper()
		f := acquisition.TransferFile{Status: "ambiguous", Directory: "/remote", SkippedVideos: skipped}
		for _, name := range names {
			p := filepath.Join(root, name)
			if _, err := os.Stat(p); os.IsNotExist(err) {
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("film"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f.Videos = append(f.Videos, acquisition.TorrentVideo{Path: name, Name: filepath.Base(p), Size: 4})
		}
		return s.videoCandidates(t.Context(), r, j, f)
	}
	const a, b = "Film.2024.CD01.webm", "Film.2024.CD02.webm"
	options := choice(b, a)
	if len(options) != 1 || len(options[0].parts) != 2 || options[0].parts[0].Path != a || options[0].option.Size != 8 {
		t.Fatal(options)
	}
	skipped = true
	if got := choice(a, b); len(got) != 0 {
		t.Fatal("accepted a subset of the movie discs")
	}
	skipped = false
	key := options[0].option.Key
	if got := choice(a, b); len(got) != 1 || got[0].option.Key != key {
		t.Fatal("client order affected review")
	}
	for _, name := range []string{"Film.2024.CD03.webm", "Film.2024.Disc2.webm", "Film.2024.CD2of3.webm", "Film.2025.CD02.webm", "other/" + b, a} {
		if got := choice(a, name); len(got) != 0 {
			t.Fatalf("unsafe selection with %q: %+v", name, got)
		}
	}
	if importConflict(r, a) == "" || assignableFile(r.Media, a, a) {
		t.Fatal("single part passed as whole movie")
	}
	if err := os.WriteFile(filepath.Join(root, b), []byte("diff"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := choice(a, b); len(got) != 1 || got[0].option.Key == key {
		t.Fatal("second file changed without invalidating review")
	}
	r.Media.MovieEdition = "extended"
	const first = "Film.2024.Extended.CD1.webm"
	const second = "Film.2024.Extended.CD2.webm"
	if got := choice(second, first); len(got) != 1 || len(got[0].parts) != 2 || got[0].parts[0].Path != first {
		t.Fatal("labelled set", got)
	}
	for _, names := range [][2]string{{a, b}, {first, b}, {first, "Film.2024.Theatrical.CD2.webm"}, {"Theatrical/" + first, "Theatrical/" + second}, {"Film.2024.Extended.Final.Cut.CD1.webm", "Film.2024.Extended.Final.Cut.CD2.webm"}} {
		if got := choice(names[:]...); len(got) != 0 {
			t.Fatal("accepted mixed or unverified cuts", names, got)
		}
	}
	r.Media.MovieEdition = ""
	j.Upgrade = true
	if len(choice(a, b)) != 0 {
		t.Fatal("split upgrade")
	}
	j.Upgrade = false
	j.ClientBinding = strings.Repeat("c", 64)
	for _, mode := range []string{"selective", "transcode"} {
		j.ImportMode = mode
		if got := choice(a, b); len(got) != 1 || len(got[0].parts) != 2 {
			t.Fatal("split conversion", mode, got)
		}
	}
	j.ImportMode = "copy"
	if err := os.Rename(filepath.Join(root, b), filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(root, a), filepath.Join(root, b)); err != nil {
		t.Fatal(err)
	}
	if len(choice(a, b)) != 0 {
		t.Fatal("two names for the same disc")
	}
}
