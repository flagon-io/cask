package acquisition

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestShelfSubmission(t *testing.T) {
	for _, tc := range []struct {
		kind, provider, folder, file string
		issue                        int
	}{
		{"books", "isbn:9780306406157", "", "Book {isbn-9780306406157}.pdf", 0},
		{"audiobooks", "isbn:9780306406157", "Book {isbn-9780306406157} [chapters-1]", "01.flac", 0},
		{"magazines", "issn:03178471#12", "Book {issn-0317-8471}", "Book #12.pdf", 12},
		{"comics", "comicvine:123", "Book {comicvine-123} [issues-50-51]", "Book #50-51.cbz", 0},
		{"music", "group:00000000-0000-4000-8000-000000000011", "Book {mbid-00000000-0000-4000-8000-000000000012} [tracks-1]", "01.flac", 0},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			testShelfSubmission(t, tc.kind, tc.provider, tc.folder, tc.file, tc.issue)
		})
	}
}

func testShelfSubmission(t *testing.T, kind, provider, folder, file string, issue int) {
	encode := func(s string) string { return fmt.Sprintf("%d:%s", len(s), s) }
	info := "d6:lengthi333e4:name" + encode(file)
	if folder != "" {
		info = "d5:filesld6:lengthi333e4:pathl" + encode(file) + "eee4:name" + encode(folder)
	}
	info += "12:piece lengthi16384e6:pieces20:01234567890123456789e"
	wanted := "The Book"
	if issue != 0 {
		wanted += " #12"
	}
	hash := fmt.Sprintf("%x", sha1.Sum([]byte(info)))
	var reads, writes atomic.Int32
	var present, late, renamed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/collections/target":
			if r.Header.Get("Authorization") != "Bearer internal" || r.Header.Get("X-Cask-Admin") != "true" || r.URL.Query().Get("kind") != kind || r.URL.Query().Get("issue") != fmt.Sprint(issue) {
				t.Error("missing service credentials")
			}
			if present.Load() {
				w.WriteHeader(409)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"title": wanted, "provider_id": provider, "lossless": kind == "music"})
			return
		case "/indexer":
			title := strings.ReplaceAll(wanted, " ", ".") + filepath.Ext(file)
			if renamed.Load() {
				title += ".Second.Edition"
			}
			fmt.Fprintf(w, `<rss><channel><item><title>Another Release</title><size>333</size><enclosure url="/wrong"/><attr name="infohash" value="%s"/></item><item><title>%s</title><size>333</size><enclosure url="/file?key=secret"/><attr name="infohash" value="%s"/></item></channel></rss>`, strings.Repeat("a", 40), title, hash)
			return
		case "/file":
			reads.Add(1)
			if late.Load() {
				present.Store(true)
			}
			fmt.Fprint(w, "d4:info"+info+"e")
			return
		}
		var rpc struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("bad rpc")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			w.Header().Set("Set-Cookie", "_session_id=test")
		case "web.connected":
		case "core.get_session_state":
			result = []string{}
		case "core.add_torrent_file":
			writes.Add(1)
			result = hash
		default:
			t.Error(rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": result, "id": 1})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil || s.ConnectCollectionCatalog(srv.URL) != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	client, _ := ident.NewV7()
	source, _ := ident.NewV7()
	for id, c := range map[string]contract.AcquisitionConnectionConfig{
		client: {Name: "Client", Kind: "deluge", URL: srv.URL, Enabled: true, Secret: "password"},
		source: {Name: "Source", Kind: "torznab", URL: srv.URL + "/indexer", Enabled: true, Secret: "secret"},
	} {
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	in := contract.ShelfSearch{Kind: kind, Issue: issue, Revision: 1, ClientID: client, SourceID: source}
	preview, err := s.searchShelf(t.Context(), "internal", in)
	if err != nil || len(preview.Items) != 1 || reads.Load() != 0 || writes.Load() != 0 {
		t.Fatal(preview, err)
	}
	raw, _ := json.Marshal(preview)
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), hash) {
		t.Fatal("leaked source data")
	}
	in.Selection = preview.Items[0].Selection
	renamed.Store(true)
	if _, err = s.searchShelf(t.Context(), "internal", in); err == nil || reads.Load() != 0 {
		t.Fatal("accepted changed listing")
	}
	renamed.Store(false)
	late.Store(true)
	if _, err = s.searchShelf(t.Context(), "internal", in); err == nil || writes.Load() != 0 {
		t.Fatal("ignored late local copy")
	}
	late.Store(false)
	present.Store(false)
	for i := 0; i < 2; i++ {
		out, err := s.searchShelf(t.Context(), "internal", in)
		if err != nil || out.Status != "submitted" || writes.Load() != 1 || reads.Load() != 2 {
			t.Fatal(out, err, reads.Load(), writes.Load())
		}
		s = open()
	}
}
