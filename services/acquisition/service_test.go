package acquisition

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func put(t *testing.T, s *Service, kind, endpoint, username, secret string) contract.AcquisitionConnection {
	t.Helper()
	id, err := ident.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: kind, Kind: kind, URL: endpoint, Enabled: true, Username: username, Secret: secret}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestOperatorLocksAllClients(t *testing.T) {
	t.Setenv("CASK_CLIENTS_READ_ONLY", "invalid")
	if _, err := Open(""); err == nil {
		t.Fatal("invalid guard ignored")
	}
	t.Setenv("CASK_CLIENTS_READ_ONLY", "true")
	path := filepath.Join(t.TempDir(), "clients.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"deluge", "qbittorrent", "transmission", "nzbget", "sabnzbd"} {
		c := savedConnection{AcquisitionConnection: contract.AcquisitionConnection{Kind: kind, Enabled: true, AllowSubmissions: true}}
		if s.canSubmit(c) {
			t.Fatal(kind)
		}
		if got := s.submitOnce(contract.MovieDispatch{}, c, func() contract.MovieResult {
			t.Fatal("client contacted under guard", kind)
			return contract.MovieResult{}
		}); got.Status != "blocked" {
			t.Fatal(kind)
		}
		id, _ := ident.NewV7()
		config := contract.AcquisitionConnectionConfig{Name: kind, Kind: kind, URL: "http://fixture", Enabled: true, Secret: "example", AllowSubmissions: kind != "deluge", ReadOnlyDeluge: new(false)}
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: config}); err == nil {
			t.Fatal("saved a grant", kind)
		}
	}
	if !put(t, s, "deluge", "http://fixture", "", "fixture").ReadOnlyDeluge {
		t.Fatal("new client was writable")
	}
	t.Setenv("CASK_CLIENTS_READ_ONLY", "false")
	reopened, err := Open(path)
	if err != nil || len(reopened.movieEndpoints().Clients) != 0 {
		t.Fatal("observed queue gained access after restart", err)
	}
}

func TestDelugeReadOnlyPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "deluge", "http://fixture", "", "fixture")
	if len(s.movieEndpoints().Clients) != 1 {
		t.Fatal("existing Deluge connection lost submission access")
	}
	readOnly := true
	in := contract.AcquisitionConnectionWrite{Revision: c.Revision, AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: c.Name, URL: c.URL, Kind: c.Kind, Enabled: true, ReadOnlyDeluge: &readOnly}}
	c, err = s.Put(c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Editing with a client that predates this field must not restore writes.
	in.Revision, in.Name, in.ReadOnlyDeluge = c.Revision, "renamed", nil
	c, err = s.Put(c.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := s.connection(c.ID)
	if !ok || !cfg.Enabled || !cfg.ReadOnlyDeluge || s.canSubmit(cfg) || len(s.movieEndpoints().Clients) != 0 {
		t.Fatal("read-only queue available for submission")
	}
	if q := s.movieEndpoints().DelugeQueues; len(q) != 1 || q[0].Binding != cfg.binding() || q[0].Name != "renamed" {
		t.Fatal("missing pinned queue", q)
	}
	readOnly = false
	in.Revision, in.ReadOnlyDeluge = c.Revision, &readOnly
	if _, err := s.Put(c.ID, in); err != nil || len(s.movieEndpoints().Clients) != 1 {
		t.Fatal("explicit submission permission", err)
	}
}

func TestArchiveLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "deluge", "http://fixture", "", "fixture")
	if c.ArchiveLimitGiB != 0 {
		t.Fatal("unpacking enabled by default")
	}
	limit := 129
	in := contract.AcquisitionConnectionWrite{Revision: c.Revision, AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: c.Name, URL: c.URL, Kind: c.Kind, Enabled: true, ArchiveLimitGiB: &limit}}
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("unbounded")
	}
	limit = 8
	saved, err := s.Put(c.ID, in)
	if err != nil || saved.ArchiveLimitGiB != limit {
		t.Fatal(saved, err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in.Revision = saved.Revision
	in.ArchiveLimitGiB = nil
	in.Name = "Renamed"
	saved, err = s.Put(c.ID, in)
	if err != nil || saved.ArchiveLimitGiB != limit {
		t.Fatal("older client lost setting", err)
	}
	in.Revision = saved.Revision
	in.ArchiveLimitGiB = &limit
	in.Kind = "transmission"
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("accepted non-Deluge archive limit")
	}
	in.Kind = c.Kind
	limit = 0
	saved, err = s.Put(c.ID, in)
	if err != nil || saved.ArchiveLimitGiB != 0 {
		t.Fatal("failed to disable", err)
	}
}

func TestSeedingProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	c := put(t, s, "deluge", "http://fixture", "", "fixture")
	if c.ProtectSeeding {
		t.Fatal("unexpected override on new connection")
	}
	opt := true
	in := contract.AcquisitionConnectionWrite{Revision: c.Revision, AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: c.Name, URL: c.URL, Kind: c.Kind, Enabled: true, ProtectSeeding: &opt}}
	saved, err := s.Put(c.ID, in)
	if err != nil || !saved.ProtectSeeding {
		t.Fatal(saved, err)
	}
	s = open()
	stored, ok := s.connection(c.ID)
	if !ok || !stored.driverConnection().ProtectSeeding {
		t.Fatal("protection lost after restart")
	}
	in.Revision = saved.Revision
	in.ProtectSeeding = nil
	in.Name = "Renamed"
	saved, err = s.Put(c.ID, in)
	if err != nil || !saved.ProtectSeeding {
		t.Fatal("older client dropped preference", err)
	}
	in.Revision = saved.Revision
	in.URL = "http://other"
	in.Secret = "new"
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("inherited preference across hosts")
	}
	in.ProtectSeeding = &opt
	in.Kind = "torznab"
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("accepted seeding setting on an indexer")
	}
	in.Kind = c.Kind
	in.URL = c.URL
	opt = false
	saved, err = s.Put(c.ID, in)
	if err != nil || saved.ProtectSeeding {
		t.Fatal("could not restore daemon defaults", err)
	}
}

func TestPersistenceAndCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acquisition", "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "torznab", "http://fixture/api", "", "private-token")
	b, _ := json.Marshal(s.Connections())
	if strings.Contains(string(b), "private-token") || !c.HasSecret || c.Revision != 1 {
		t.Fatal("credential leaked or bad revision")
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("unsafe state file: %v %v", st, err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "renamed", Kind: c.Kind, URL: c.URL, Enabled: true}, Revision: 1}
	edited, err := s.Put(c.ID, in)
	if err != nil || edited.Revision != 2 || !edited.HasSecret {
		t.Fatalf("update: %+v %v", edited, err)
	}
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("stale edit accepted")
	}
	in.Revision = 2
	in.URL = "http://other/api"
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("credential transferred to new endpoint")
	}
	in.ClearSecret = true
	edited, err = s.Put(c.ID, in)
	if err != nil || edited.HasSecret {
		t.Fatal("clear failed", err)
	}
	if err = s.Delete(c.ID, 2); err == nil {
		t.Fatal("stale delete accepted")
	}
	if err = s.Delete(c.ID, 3); err != nil {
		t.Fatal(err)
	}
	if len(s.Connections().Items) != 0 {
		t.Fatal("delete failed")
	}
	for _, case_ := range []struct {
		token, admin string
		code         int
	}{{"", "true", 401}, {"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "false", 403}, {"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "true", 200}} {
		r := httptest.NewRequest("GET", "/v1/connections", nil)
		r.Header.Set("Authorization", "Bearer "+case_.token)
		r.Header.Set("X-Cask-Admin", case_.admin)
		w := httptest.NewRecorder()
		s.Handler("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa").ServeHTTP(w, r)
		if w.Code != case_.code {
			t.Fatalf("access %d want %d", w.Code, case_.code)
		}
	}
}
func TestIndexersAndPartialFailure(t *testing.T) {
	var redirects atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirects.Add(1) }))
	defer target.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("mutation")
		}
		if r.URL.Path == "/bad" {
			http.Redirect(w, r, target.URL, http.StatusFound)
			return
		}
		q := r.URL.Query()
		if q.Get("apikey") != "private-token" {
			t.Error("missing key")
		}
		if q.Get("t") == "caps" {
			fmt.Fprint(w, `<caps><limits max="100"/><searching><search available="yes"/></searching><categories><category id="2000" name="Movies"><subcat id="2040" name="HD"/></category></categories></caps><!-- trailer -->`)
			return
		}
		if q.Get("t") != "search" || q.Get("q") != "Linux ISO" || q.Get("cat") != "2000" || q.Get("limit") != "25" || q.Get("offset") != "0" {
			t.Error("bad search parameters")
		}
		fmt.Fprint(w, `<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><torznab:response total="1" offset="0"/><item><title>Linux ISO</title><guid>https://private/path?key=private-token</guid><link>https://private/key</link><pubDate>Mon, 21 Dec 2026 10:00:00 +0000</pubDate><torznab:attr name="size" value="1000"/><torznab:attr name="seeders" value="7"/><torznab:attr name="category" value="2000"/></item></channel></rss>`)
	}))
	defer upstream.Close()
	s, _ := Open("")
	c := put(t, s, "torznab", upstream.URL+"/torznab", "", "private-token")
	put(t, s, "newznab", upstream.URL+"/newznab", "", "private-token")
	put(t, s, "torznab", upstream.URL+"/bad", "", "private-token")
	probe, err := s.Probe(context.Background(), c.ID)
	if err != nil || !probe.Reachable || len(probe.Capabilities.Categories) != 2 {
		t.Fatal(probe, err)
	}
	out, err := s.Search(context.Background(), "Linux ISO", "", 2000, 25, 0)
	if err != nil || len(out.Items) != 2 || len(out.Sources) != 3 || out.Sources[2].Status != "unavailable" || redirects.Load() != 0 {
		t.Fatalf("bad search %+v %v", out, err)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "private-token") || strings.Contains(string(b), "https://private/") {
		t.Fatal("secret leaked")
	}
	if out.Items[0].Seeders == nil || *out.Items[0].Seeders != 7 || out.Items[1].Seeders != nil || out.Items[0].Protocol != "torrent" || out.Items[1].Protocol != "usenet" {
		t.Fatal("normalization failed")
	}
}
func TestTransfers(t *testing.T) {
	var logins atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/qb/api/v2/torrents/info":
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer qbt_1234567890123456789012345678" {
				t.Error("invalid qbit auth")
			}
			fmt.Fprint(w, `[{"hash":"private-hash","name":"ISO torrent","category":"Family Movies","tags":"kids, weekend","state":"downloading","progress":0.5,"size":1000,"dlspeed":20,"eta":50,"upspeed":5,"uploaded":125,"ratio":0.25}]`)
		case "/legacy/api/v2/auth/login":
			logins.Add(1)
			if r.Method != "POST" || r.ParseForm() != nil || r.Form.Get("password") != "private-token" {
				t.Error("invalid login")
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "private-cookie"})
			fmt.Fprint(w, "Ok.")
		case "/legacy/api/v2/torrents/info":
			if c, e := r.Cookie("SID"); e != nil || c.Value != "private-cookie" {
				w.WriteHeader(403)
				return
			}
			fmt.Fprint(w, `[{"hash":"legacy","name":"Legacy torrent","category":"private-token","state":"uploading","progress":1,"upspeed":-1,"uploaded":-1,"ratio":-1}]`)
		case "/transmission/rpc", "/legacy-transmission/rpc":
			if r.Header.Get("X-Transmission-Session-Id") != "fixture-session" {
				w.Header().Set("X-Transmission-Session-Id", "fixture-session")
				w.WriteHeader(409)
				return
			}
			var payload struct {
				Method string `json:"method"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Error("invalid RPC")
			}
			if r.URL.Path == "/legacy-transmission/rpc" {
				if payload.Method == "torrent_get" {
					fmt.Fprint(w, `{"result":"method name not recognized"}`)
					return
				}
				if payload.Method != "torrent-get" {
					t.Error("mutation")
				}
				fmt.Fprint(w, `{"result":"success","arguments":{"torrents":[{"hashString":"hash","name":"Legacy Transmission","labels":["Classics"],"status":6,"percentDone":1,"rateUpload":0,"uploadedEver":2048,"uploadRatio":2.0}]}}`)
				return
			}
			if payload.Method != "torrent_get" {
				t.Error("mutation")
			}
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"torrents":[{"hash_string":"hash","name":"Transmission ISO","labels":["Archive","Arts"],"status":4,"percent_done":0.2,"total_size":1000,"rate_download":10,"eta":90,"rate_upload":7,"uploaded_ever":150,"upload_ratio":0.75}]}}`)
		case "/sab/api":
			if r.Method != "GET" || r.URL.Query().Get("mode") != "queue" || r.URL.Query().Get("apikey") != "private-token" {
				t.Error("invalid SAB request")
			}
			fmt.Fprint(w, `{"queue":{"paused":false,"slots":[{"nzo_id":"private-id","filename":"SAB ISO","cat":"Series\nHD private-token","status":"Downloading","percentage":"25","mb":"100","timeleft":"0:01:20"}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	s, _ := Open("")
	put(t, s, "qbittorrent", upstream.URL+"/qb", "", "qbt_1234567890123456789012345678")
	legacy := put(t, s, "qbittorrent", upstream.URL+"/legacy", "user", "private-token")
	put(t, s, "transmission", upstream.URL+"/transmission/rpc", "", "")
	put(t, s, "transmission", upstream.URL+"/legacy-transmission/rpc", "", "")
	put(t, s, "sabnzbd", upstream.URL+"/sab", "", "private-token")
	q, err := s.Queue(context.Background())
	if err != nil || len(q.Items) != 5 {
		t.Fatalf("queue %+v %v", q, err)
	}
	if *q.Items[0].Progress != 0.5 || q.Items[1].Status != "seeding" || *q.Items[2].Progress != 0.2 || q.Items[3].Status != "seeding" || *q.Items[4].Progress != 0.25 || q.Items[4].DownloadBytesPerSecond != nil {
		t.Fatal("invalid transfer normalization")
	}
	if q.Items[0].Category != "Family Movies" || q.Items[0].Label != "kids, weekend" || q.Items[1].Category != "[redacted]" || q.Items[2].Label != "Archive, Arts" || q.Items[3].Label != "Classics" || q.Items[4].Category != "SeriesHD [redacted]" {
		t.Fatal("queue labels or categories missing or unredacted")
	}
	for i, query := range []string{"weekend FAMILY", "legacy torrent", "arts archive", "classics", "SeriesHD"} {
		page, err := s.queuePage(t.Context(), 50, 0, query, "")
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != q.Items[i].ID {
			t.Fatalf("filter %q failed: %v", query, err)
		}
		if i == 4 {
			if len(page.History) != 0 {
				t.Fatal("usenet leaked into torrent history")
			}
		} else if len(page.History) != 1 || page.History[0].ID != q.Items[i].ID {
			t.Fatalf("history filter %q failed", query)
		}
	}
	for _, tc := range []struct {
		index       int
		rate, total int64
		ratio       float64
	}{{0, 5, 125, .25}, {2, 7, 150, .75}, {3, 0, 2048, 2}} {
		item := q.Items[tc.index]
		if item.UploadBytesPerSecond == nil || *item.UploadBytesPerSecond != tc.rate || item.UploadedBytes == nil || *item.UploadedBytes != tc.total || item.ShareRatio == nil || *item.ShareRatio != tc.ratio {
			t.Fatal("incorrect seeding statistics", item)
		}
	}
	for _, i := range []int{1, 4} {
		if item := q.Items[i]; item.UploadBytesPerSecond != nil || item.UploadedBytes != nil || item.ShareRatio != nil {
			t.Fatal("unexpected seeding statistics", item)
		}
	}
	if _, err = s.Probe(context.Background(), legacy.ID); err != nil || logins.Load() != 1 {
		t.Fatal("session not reused", err, logins.Load())
	}
	b, _ := json.Marshal(q)
	if strings.Contains(string(b), "private-") {
		t.Fatal("raw identity or credential leaked")
	}
}

func TestPrivateInspectionScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	allow := true
	origin := "https://tracker.example"
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torrent_rss", Name: "Private", URL: "https://feed.example/rss", Enabled: true, InspectPrivateEnclosures: &allow}}
	if _, err := s.Put(id, in); err == nil {
		t.Fatal("enabled inspection without pinned tracker")
	}
	in.PrivateTrackerOrigin = &origin
	c, err := s.Put(id, in)
	if err != nil || !c.InspectPrivateEnclosures {
		t.Fatal(c, err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in.Revision = c.Revision
	in.InspectPrivateEnclosures = nil
	in.Name = "Renamed"
	c, err = s.Put(id, in)
	if err != nil || !c.InspectPrivateEnclosures {
		t.Fatal("lost opt-in after restart and rename", err)
	}
	origin = "https://another.example"
	in.Revision = c.Revision
	c, err = s.Put(id, in)
	if err != nil || c.InspectPrivateEnclosures {
		t.Fatal("inherited consent across trackers", err)
	}
}
func TestTrackerSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "torznab", "http://source/api", "", "secret")
	origin := "https://tracker.example/"
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: c.Kind, Name: c.Name, URL: c.URL, Enabled: true, PrivateTrackerOrigin: &origin}, Revision: c.Revision}
	c, err = s.Put(c.ID, in)
	if err != nil || c.PrivateTrackerOrigin != "https://tracker.example" {
		t.Fatal(c, err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in.Revision = c.Revision
	in.PrivateTrackerOrigin = nil
	c, err = s.Put(c.ID, in)
	if err != nil || c.PrivateTrackerOrigin != "https://tracker.example" {
		t.Fatal("legacy edit lost private setting", err)
	}
	in.Revision = c.Revision
	in.PrivateTrackerOrigin = &origin
	origin = "https://tracker.example/secret"
	if _, err = s.Put(c.ID, in); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("accepted or echoed secret path")
	}
	origin = ""
	c, err = s.Put(c.ID, in)
	if err != nil || c.PrivateTrackerOrigin != "" {
		t.Fatal("failed to clear", err)
	}
	in.Kind = "newznab"
	in.Revision = c.Revision
	in.Secret = "new-key"
	origin = "https://tracker.example"
	if _, err = s.Put(c.ID, in); err == nil {
		t.Fatal("tracker on unrelated source")
	}
}
