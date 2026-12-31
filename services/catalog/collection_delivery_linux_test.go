package catalog

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestShelfDelivery(t *testing.T) {
	const album = "00000000-0000-4000-8000-000000000003"
	for _, tc := range []struct{ kind, folder, file, id, provider string }{
		{"books", "Author", "Book {isbn-9780306406157}.pdf", "9780306406157", "isbn:9780306406157"},
		{"audiobooks", "Book {isbn-9780306406157} [chapters-1]", "01.flac", "9780306406157", "isbn:9780306406157"},
		{"magazines", "Orbit May {issn-0317-8471}", "Orbit #12.pdf", "0317-8471", "issn:03178471#12"},
		{"music", "Album {mbid-" + album + "} [tracks-1]", "01.flac", album, "mbid:" + album},
		{"comics", "Sky {comicvine-123} [issues-50-51]", "Sky #50-51.pdf", "123", "comicvine:123"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx := t.Context()
			s := &Service{configPath: filepath.Join(t.TempDir(), "catalog.json"), library: t.TempDir()}
			s.WithCollectionDownloads(t.TempDir())
			if err := os.Mkdir(filepath.Join(s.library, tc.kind), 0700); err != nil {
				t.Fatal(err)
			}
			db, err := s.progressStore()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := contract.PublicationWatch{Title: "Title", Author: "Author", Identifier: tc.id, FirstDate: "2020-01-01"}
			if tc.kind == "magazines" {
				w.FirstIssue = 12
				w.Frequency = "monthly"
				w.Author = ""
			}
			if tc.kind == "music" {
				w.RequireLossless = true
			}
			data, _ := json.Marshal([]contract.PublicationWatch{w})
			if _, err = db.Exec("INSERT INTO publication_settings(kind,revision,watches) VALUES(?,1,?)", tc.kind, data); err != nil {
				t.Fatal(err)
			}
			id, _ := ident.NewV7()
			dir := filepath.Join(s.collectionDownloads, "client", "cask-collections", id, tc.folder)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(dir, tc.file)
			if strings.HasSuffix(source, ".flac") {
				for _, bin := range []string{"ffmpeg", "ffprobe"} {
					if _, err := exec.LookPath(bin); err != nil {
						t.Skip(bin)
					}
				}
				if err := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=d=1:r=16000:cl=mono", source).Run(); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			original, err := os.Stat(source)
			if err != nil {
				t.Fatal(err)
			}
			name := tc.folder + "/" + tc.file
			in := contract.ShelfDelivery{Kind: tc.kind, Revision: 1, Subfolder: "client", DispatchID: id, ProviderID: tc.provider, Files: map[string]int64{name: original.Size()}}
			preview, err := s.reviewPackages(ctx, tc.kind, "", &in)
			if err != nil || len(preview.Offers) != 1 {
				t.Fatal(preview, err)
			}
			key := preview.Offers[0].Selection
			in.Files[name]++
			if _, err = s.reviewPackages(ctx, tc.kind, key, &in); err == nil {
				t.Fatal("accepted wrong size")
			}
			in.Files[name]--
			in.Subfolder = "../client"
			if _, err = s.reviewPackages(ctx, tc.kind, key, &in); err == nil {
				t.Fatal("accepted path escape")
			}
			in.Subfolder = "client"
			got, err := s.reviewPackages(ctx, tc.kind, key, &in)
			if err != nil || !got.Imported {
				t.Fatal(got, err)
			}
			if _, err = s.reviewPackages(ctx, tc.kind, key, &in); err == nil {
				t.Fatal("replayed import")
			}
			copyInfo, err := os.Stat(filepath.Join(s.library, tc.kind, tc.folder, tc.file))
			if err != nil || os.SameFile(copyInfo, original) || copyInfo.Size() != original.Size() {
				t.Fatal("copy failed", err)
			}
			if unchanged, err := os.Stat(source); err != nil || !os.SameFile(original, unchanged) {
				t.Fatal("seeding file changed")
			}
		})
	}
}
