package acquisition

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestTorrentSubmissionGrant(t *testing.T) {
	for _, kind := range []string{"qbittorrent", "transmission"} {
		t.Run(kind, func(t *testing.T) { checkTorrentGrant(t, kind) })
	}
}
func checkTorrentGrant(t *testing.T, kind string) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	ctx := t.Context()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/indexer" {
			t.Error("unexpected client request")
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, `<rss><channel><item><title>The.Movie.2026.1080p</title><guid>id</guid><enclosure url="magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" length="333"/><attr name="seeders" value="8"/></item></channel></rss>`)
	}))
	defer srv.Close()
	source := put(t, s, "torznab", srv.URL+"/indexer", "", "secret")
	secret := "qbt_1234567890123456789012345678"
	if kind == "transmission" {
		secret = ""
	}
	client := put(t, s, kind, srv.URL, "", secret)
	search := contract.MovieSearch{Title: "The Movie", Year: "2026", Quality: "1080p", RequestID: "test"}
	check := func(allowed bool) {
		t.Helper()
		opts, _, _ := s.movieOptions(ctx, search)
		if len(opts.Items) != 1 || (len(opts.Clients) == 1) != allowed || (len(s.movieEndpoints().Clients) == 1) != allowed || client.AllowSubmissions != allowed {
			t.Fatalf("unexpected availability for grant=%t", allowed)
		}
		revision := client.Revision
		if allowed {
			revision--
		} // A stale selection cannot use a new grant.
		selection := contract.MovieSelection{Quality: search.Quality, ClientID: client.ID, ClientRevision: revision, ReleaseID: opts.Items[0].ID}
		if s.dispatch(ctx, contract.MovieDispatch{Search: search, Selection: selection}).Status != "blocked" {
			t.Fatal("invalid selection allowed")
		}
		if s.transferFile(ctx, contract.TransferLookup{ClientID: client.ID, ClientRevision: revision}).Status != "changed" {
			t.Fatal("invalid import allowed")
		}
	}
	edit := func(c contract.AcquisitionConnection, allow bool) (contract.AcquisitionConnection, error) {
		return s.Put(c.ID, contract.AcquisitionConnectionWrite{Revision: c.Revision, AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: c.Kind, Name: c.Name, URL: c.URL, Enabled: true, AllowSubmissions: allow}})
	}
	check(false)
	if _, err := edit(source, true); err == nil {
		t.Fatal("indexer accepted a download grant")
	}
	for _, allow := range []bool{true, false, true} {
		saved, err := edit(client, allow)
		if err != nil || saved.Revision != client.Revision+1 {
			t.Fatalf("grant change failed: %v", err)
		}
		s = open()
		current, ok := s.connection(client.ID)
		if !ok || !reflect.DeepEqual(current.AcquisitionConnection, saved) {
			t.Fatal("did not persist connection")
		}
		client = saved
		check(allow)
	}
}
