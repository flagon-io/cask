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

func TestDelugeAbsentNeedsCurrentCompleteSession(t *testing.T) {
	var response atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("bad RPC")
			return
		}
		switch rpc.Method {
		case "auth.login":
			w.Header().Set("Set-Cookie", "_session_id=test")
		case "web.connected":
		case "core.get_session_state":
			fmt.Fprintf(w, `{"result":%s,"id":1}`, response.Load())
			return
		default:
			t.Error("unexpected RPC", rpc.Method)
		}
		fmt.Fprint(w, `{"result":true,"id":1}`)
	}))
	defer srv.Close()
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	id, err := ident.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Deluge", Kind: "deluge", URL: srv.URL, Enabled: true, Secret: "pass"}})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.connection(id)
	lookup := contract.TransferLookup{ClientID: id, ClientRevision: 1, ClientBinding: c.binding(), Hash: strings.Repeat("a", 40)}
	for raw, want := range map[string]bool{
		"[]": true, `["` + strings.Repeat("b", 40) + `"]`: true,
		`["` + strings.ToUpper(lookup.Hash) + `"]`: false,
		"null": false, "{}": false, `["bad"]`: false, `[null]`: false,
	} {
		response.Store(raw)
		if s.delugeAbsent(t.Context(), lookup) != want {
			t.Fatal("incorrect absence result for", raw)
		}
	}
	response.Store("[]")
	lookup.ClientRevision++
	if s.delugeAbsent(t.Context(), lookup) {
		t.Fatal("accepted stale revision")
	}
	lookup.ClientRevision--
	lookup.ClientBinding = ""
	if s.delugeAbsent(t.Context(), lookup) {
		t.Fatal("accepted missing binding")
	}
}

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
		"a": {hash: "same", viaFile: true},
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
			target.viaFile = true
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

func TestPrivateTrackerRejectsUnverifiedDispatch(t *testing.T) {
	const info = "d6:lengthi333e4:name4:Demo12:piece lengthi16384e6:pieces20:012345678901234567897:privatei1ee"
	hash := fmt.Sprintf("%x", sha1.Sum([]byte(info)))
	var clientCalls, fetches atomic.Int32
	var fileAvailable atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/indexer":
			enclosure := ""
			if fileAvailable.Load() {
				enclosure = "<enclosure url=\"/file\"/>"
			}
			fmt.Fprintf(w, "<rss><channel><item><title>The.Movie.2026.1080p</title><size>333</size><link>magnet:?xt=urn:btih:%s</link>%s<attr name=\"seeders\" value=\"8\"/></item></channel></rss>", hash, enclosure)
		case "/file":
			fetches.Add(1)
			const url = "https://unexpected.example/private-passkey/announce"
			fmt.Fprintf(w, "d8:announce%d:%s4:info%se", len(url), url, info)
		default:
			clientCalls.Add(1)
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	client := put(t, s, "deluge", srv.URL, "", "fixture")
	source, _ := ident.NewV7()
	origin := "https://tracker.example"
	_, err = s.Put(source, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torznab", Name: "private", URL: srv.URL + "/indexer", Enabled: true, PrivateTrackerOrigin: &origin}})
	if err != nil {
		t.Fatal(err)
	}
	q := contract.MovieSearch{Title: "The Movie", Year: "2026", Quality: "1080p", RequestID: "test"}
	if opts, _, _ := s.movieOptions(t.Context(), q); len(opts.Items) != 0 {
		t.Fatal("bare magnet eligible for private submission")
	}
	fileAvailable.Store(true)
	opts, _, _ := s.movieOptions(t.Context(), q)
	if len(opts.Items) != 1 || fetches.Load() != 0 {
		t.Fatal("expected one unfetched private listing")
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: q.Quality, ClientID: client.ID, ClientRevision: client.Revision, ReleaseID: opts.Items[0].ID}}
	out := s.dispatch(t.Context(), in)
	raw, _ := json.Marshal(out)
	if out.Status != "blocked" || fetches.Load() != 1 || clientCalls.Load() != 0 || strings.Contains(string(raw), "private-passkey") {
		t.Fatal("untrusted announce was not safely rejected")
	}
}
