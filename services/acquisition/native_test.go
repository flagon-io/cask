package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestMovieSelectionAndSubmission(t *testing.T) {
	hash := strings.Repeat("a", 40)
	magnet := "magnet:?xt=urn:btih:" + hash
	for _, bad := range []string{"https://example.invalid/file", magnet + "&xt=urn:btih:" + hash, magnet + "0", "magnet:?xt=urn:btih:" + strings.Repeat("X", 40)} {
		if adapter.MagnetHash(bad) != "" {
			t.Fatal("unsafe magnet")
		}
	}
	q := contract.MovieSearch{Title: "The Movie", Year: "2026", Quality: "1080p", RequestID: "test"}
	size, seeds := int64(12), 3
	for _, title := range []string{"The Movie 2025 1080p", "The Movie 2026 720p", "The Movie 2026 1080p 2160p", "The Movie 2026 S01E02 1080p", "The Movie 2026 CAM 1080p", "Other The Movie 2026 1080p"} {
		if _, ok := matchMovie(q, savedConnection{}, adapter.Release{Title: title, Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: magnet}); ok {
			t.Fatal(title)
		}
	}
	var adds atomic.Int32
	var duplicate atomic.Bool
	var uncertain atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/indexer" {
			fmt.Fprintf(w, `<rss><channel><item><title>The.Movie.2026.1080p</title><guid>secret</guid><enclosure url="%s&amp;xs=http://private" length="333"/><attr name="seeders" value="8"/></item></channel></rss>`, magnet)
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
			if duplicate.Load() {
				result = []string{hash}
			}
		case "core.add_torrent_magnet":
			adds.Add(1)
			if rpc.Params[0] != magnet {
				t.Error("unsafe URI")
			}
			if uncertain.Load() {
				w.WriteHeader(500)
				return
			}
			result = hash
		default:
			t.Errorf("unexpected %s", rpc.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result, "id": 1})
	}))
	defer srv.Close()
	s, _ := Open("")
	clientID, _ := ident.NewV7()
	sourceID, _ := ident.NewV7()
	for id, c := range map[string]contract.AcquisitionConnectionConfig{
		clientID: {Name: "Client", Kind: "deluge", URL: srv.URL, Enabled: true, Secret: "pass"},
		sourceID: {Name: "Source", Kind: "torznab", URL: srv.URL + "/indexer", Enabled: true, Secret: "secret"},
	} {
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	opts, _, _ := s.movieOptions(ctx, q)
	encoded, _ := json.Marshal(opts)
	if len(opts.Items) != 1 || len(opts.Clients) != 1 || strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), hash) || adds.Load() != 0 {
		t.Fatal("bad preview")
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: q.Quality, ClientID: clientID, ClientRevision: 2, ReleaseID: opts.Items[0].ID}}
	if s.dispatch(ctx, in).Status != "blocked" {
		t.Fatal("stale client")
	}
	in.Selection.ClientRevision = 1
	duplicate.Store(true)
	if s.dispatch(ctx, in).Status != "blocked" || adds.Load() != 0 {
		t.Fatal("duplicate")
	}
	duplicate.Store(false)
	if s.dispatch(ctx, in).Status != "submitted" || adds.Load() != 1 {
		t.Fatal("submission")
	}
	uncertain.Store(true)
	if s.dispatch(ctx, in).Status != "needs_review" || adds.Load() != 2 {
		t.Fatal("ambiguous response")
	}
}
