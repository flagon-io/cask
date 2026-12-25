package acquisition

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestTorrentFileDispatch(t *testing.T) {
	const info = "d6:lengthi333e4:name4:Demo12:piece lengthi16384e6:pieces20:01234567890123456789e"
	hash := fmt.Sprintf("%x", sha1.Sum([]byte(info)))
	var reads, writes atomic.Int32
	var changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/indexer":
			fmt.Fprintf(w, `<rss><channel><item><title>The.Movie.2026.1080p</title><size>333</size><enclosure url="/file?key=secret"/><attr name="infohash" value="%s"/><attr name="seeders" value="8"/></item></channel></rss>`, hash)
			return
		case "/file":
			reads.Add(1)
			if r.URL.RawQuery != "key=secret" {
				t.Error("incorrect link")
			}
			if changed.Load() {
				fmt.Fprint(w, "invalid")
				return
			}
			fmt.Fprint(w, "d7:comment6:secret4:info"+info+"e")
			return
		}
		var rpc struct {
			Method string
			Params []any
		}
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
			if len(rpc.Params) != 3 || rpc.Params[0] != hash+".torrent" || rpc.Params[1] != base64.StdEncoding.EncodeToString([]byte("d4:info"+info+"e")) {
				t.Error("unexpected Deluge payload")
			}
			result = hash
		default:
			t.Error(rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": result, "id": 1})
	}))
	defer srv.Close()
	s, _ := Open("")
	client, _ := ident.NewV7()
	source, _ := ident.NewV7()
	for id, c := range map[string]contract.AcquisitionConnectionConfig{
		client: {Name: "Deluge", Kind: "deluge", URL: srv.URL, Enabled: true, Secret: "pass"},
		source: {Name: "Feed", Kind: "torznab", URL: srv.URL + "/indexer", Enabled: true, Secret: "secret"},
	} {
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	q := contract.MovieSearch{Title: "The Movie", Year: "2026", Quality: "1080p", RequestID: "test"}
	opts, _, _ := s.movieOptions(t.Context(), q)
	raw, _ := json.Marshal(opts)
	if len(opts.Items) != 1 || reads.Load() != 0 || strings.Contains(string(raw), "secret") || strings.Contains(string(raw), hash) {
		t.Fatal("bad preview")
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: q.Quality, ClientID: client, ClientRevision: 1, ReleaseID: opts.Items[0].ID}}
	changed.Store(true)
	if res := s.dispatch(t.Context(), in); res.Status != "blocked" || writes.Load() != 0 {
		t.Fatal(res)
	}
	changed.Store(false)
	if res := s.dispatch(t.Context(), in); res.Status != "submitted" || res.Hash != hash || writes.Load() != 1 || reads.Load() != 2 {
		t.Fatal(res)
	}
}

func TestManualTorrentGrouping(t *testing.T) {
	targets := map[string]releaseTarget{
		"a": {hash: "same", torrentURL: "/file"},
		"b": {hash: "same"},
		"c": {hash: "same"},
		"d": {hash: "other"},
		"e": {hash: "same"},
	}
	for _, order := range []string{"abcde", "edcba", "bacde"} {
		items := []contract.MovieCandidate{{Protocol: "usenet", ID: "1"}, {Protocol: "usenet", ID: "2"}}
		for i, r := range order {
			size := int64(10)
			if r == 'e' {
				size++
			}
			items = append(items, contract.MovieCandidate{Protocol: "torrent", ID: string(r), SizeBytes: size, Seeders: i + 1})
		}
		got := uniqueTorrents(items, targets)
		if len(got) != 5 {
			t.Fatal(got)
		}
		want := map[string]bool{"1": true, "2": true, "b": true, "d": true, "e": true}
		for _, hit := range got {
			if !want[hit.ID] {
				t.Fatal("unstable listing", got)
			}
			delete(want, hit.ID)
		}
	}
}

func TestPriorityGrouping(t *testing.T) {
	targets := map[string]releaseTarget{}
	for id, n := range map[string]int{"a": 0, "b": 3, "c": 1} {
		var c savedConnection
		c.Priority = n
		target := releaseTarget{hash: "same", source: c}
		if id == "c" {
			target.torrentURL = "/file"
		}
		targets[id] = target
	}
	for _, order := range []string{"abc", "cba", "bac"} {
		var items []contract.MovieCandidate
		for _, r := range order {
			items = append(items, contract.MovieCandidate{ID: string(r), Protocol: "torrent", SizeBytes: 100})
		}
		if got := uniqueTorrents(items, targets); len(got) != 1 || got[0].ID != "b" {
			t.Fatal(got)
		}
	}
}
