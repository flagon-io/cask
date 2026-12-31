package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestInboxReview(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000003"
	for _, tc := range []struct{ kind, folder, file, identifier string }{
		{"books", "Author", "Sunrise {isbn-9780306406157}.pdf", "9780306406157"},
		{"comics", "Sunrise {comicvine-1200} [issues-2]", "Sunrise #1-2.pdf", "1200"},
		{"magazines", "Orbit May {issn-0317-8471}", "Orbit #12.pdf", "0317-8471"},
		{"music", "Sunrise {mbid-" + id + "} [tracks-1]", "01.flac", id},
		{"audiobooks", "Sunrise {isbn-9780306406157} [chapters-1]", "01.flac", "9780306406157"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			root := t.TempDir()
			config := filepath.Join(t.TempDir(), "catalog.json")
			s := &Service{library: root, configPath: config}
			watch := contract.PublicationWatch{Author: "Author", Title: "Sunrise", FirstDate: "2020-01-01", Identifier: tc.identifier}
			if tc.kind == "magazines" {
				watch.Author = ""
				watch.FirstIssue = 12
				watch.Frequency = "monthly"
			}
			if tc.kind == "music" {
				watch.RequireLossless = true
			}
			send := func(method, path, admin string, body any, want int) contract.CollectionInbox {
				t.Helper()
				b, _ := json.Marshal(body)
				r := httptest.NewRequest(method, "/v1/collections/"+path+"?kind="+tc.kind, bytes.NewReader(b))
				r.Header.Set("Authorization", "Bearer "+token)
				r.Header.Set("X-Cask-Admin", admin)
				r.Header.Set("X-Cask-Viewer", "viewer")
				w := httptest.NewRecorder()
				s.Handler(token).ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("got %d want %d %s", w.Code, want, w.Body)
				}
				var out contract.CollectionInbox
				if path == "inbox" && want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
					t.Fatal(w.Body)
				}
				return out
			}
			send("PUT", "watches", "true", contract.PublicationSettings{Watches: []contract.PublicationWatch{watch}}, 200)
			shelf := filepath.Join(root, tc.kind)
			dir := filepath.Join(shelf, ".incoming", tc.folder)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tc.file)
			if strings.HasSuffix(path, ".flac") {
				for _, bin := range []string{"ffmpeg", "ffprobe"} {
					if _, err := exec.LookPath(bin); err != nil {
						t.Skip(bin)
					}
				}
				if err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "anullsrc=d=1:r=16000:cl=mono", path).Run(); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			send("POST", "inbox", "false", struct{}{}, 403)
			send("POST", "inbox", "true", map[string]string{"path": "../other"}, 422)
			review := func() contract.CollectionInboxRequest {
				t.Helper()
				result := send("POST", "inbox", "true", struct{}{}, 200)
				if len(result.Offers) != 1 || result.Offers[0].Folder != tc.folder {
					t.Fatal(result)
				}
				return contract.CollectionInboxRequest{Selection: result.Offers[0].Selection}
			}
			first := review()
			if err := os.Rename(path, path+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, original, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(path + ".old"); err != nil {
				t.Fatal(err)
			}
			send("POST", "inbox", "true", first, 409)
			second := review()
			send("PUT", "watches", "true", contract.PublicationSettings{Revision: 1, Watches: []contract.PublicationWatch{watch}}, 200)
			send("POST", "inbox", "true", second, 409)
			confirmation := review()
			if !send("POST", "inbox", "true", confirmation, 200).Imported {
				t.Fatal("no import")
			}
			send("POST", "inbox", "true", confirmation, 409)
			if len(send("POST", "inbox", "true", struct{}{}, 200).Offers) != 0 {
				t.Fatal("offered duplicate")
			}
			dest := filepath.Join(shelf, tc.folder, tc.file)
			src, _ := os.Stat(path)
			got, err := os.Stat(dest)
			if err != nil || os.SameFile(src, got) {
				t.Fatal("copy was not independent")
			}
			for _, file := range []string{path, dest} {
				b, err := os.ReadFile(file)
				if err != nil || !bytes.Equal(b, original) {
					t.Fatal(file, err)
				}
			}
			restarted := &Service{library: root, configPath: config}
			page, err := restarted.collection(t.Context(), tc.kind, true)
			if err != nil || len(page.Items) != 1 || page.Items[0].State != "complete" {
				t.Fatal(page, err)
			}
		})
	}
}

func TestInboxKeepsOccupiedAndChangedFiles(t *testing.T) {
	root := t.TempDir()
	folder := "Author"
	dir := filepath.Join(root, ".incoming", folder)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := "Sunset {isbn-9780306406157}.pdf"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	shelf, _ := os.OpenRoot(root)
	defer shelf.Close()
	inbox, _ := shelf.OpenRoot(".incoming")
	defer inbox.Close()
	inspect := func() (collectionPackage, error) { return inspectPackage(t.Context(), inbox, "books", folder, 1, nil) }
	p, err := inspect()
	if err != nil {
		t.Fatal(err)
	}
	if err := publishPackage(t.Context(), shelf, inbox, p, func() error { return shelf.Mkdir(folder, 0700) }); !errors.Is(err, errStaleOffer) {
		t.Fatal(err)
	}
	if err := shelf.Remove(folder); err != nil {
		t.Fatal(err)
	}
	if err := publishPackage(t.Context(), shelf, inbox, p, func() error { return os.WriteFile(path, []byte("different"), 0600) }); !errors.Is(err, errStaleOffer) {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 || entries[0].Name() != ".incoming" {
		t.Fatal(entries)
	}
	if err := os.Rename(path, filepath.Join(root, "target")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "target"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := inspect(); err == nil {
		t.Fatal("followed a link")
	}
}
