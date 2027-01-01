package acquisition

import (
	"bytes"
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
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSkippedNZBReceipts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(`{"connections":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Service {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	key := adapter.OpaqueID("monitor", "original")
	articles := adapter.NZBIdentity([]byte("<nzb><file><segments><segment>private@fixture</segment></segments></file></nzb>"))
	in := contract.MovieDispatch{Search: contract.MovieSearch{Rule: &contract.MovieRule{}}}
	adds := 0
	send := func(name, release, content string) string {
		t.Helper()
		in.DispatchID, _ = ident.NewV7()
		return s.submitNZBOnce(in, savedConnection{}, release, name, content, func() contract.MovieResult {
			adds++
			return contract.MovieResult{Status: "submitted", Hash: "job"}
		}).Status
	}
	if send("Original", key, articles) != "submitted" {
		t.Fatal("original blocked")
	}
	s = open()
	in.Search.SkipKeys = []string{key}
	alias := adapter.OpaqueID("nzb-alias", words("Different.Title"))
	if got := send("Different.Title", alias, articles); got != "skipped_mirror" || adds != 1 {
		t.Fatalf("renamed NZB status %q, client calls %d", got, adds)
	}
	s = open()
	if !s.skippedNZBNames(in.Search)[alias] || len(s.skippedNZBNames(contract.MovieSearch{})) != 0 {
		t.Fatal("lost alias or leaked into unrelated search")
	}
	raw, err := os.ReadFile(path + ".receipts")
	if err != nil || bytes.Contains(raw, []byte("private@fixture")) || bytes.Contains(raw, []byte("Different")) {
		t.Fatal("receipt must store only opaque identifiers", err)
	}
	if send("New", adapter.OpaqueID("monitor", "new"), adapter.OpaqueID("articles", "new")) != "submitted" {
		t.Fatal("different NZB rejected")
	}
	for i := 1; i < maxNZBAliases; i++ {
		if send(fmt.Sprint(i), alias, articles) != "skipped_mirror" {
			t.Fatal("alias rejected")
		}
	}
	if send("Over limit", alias, articles) != "blocked" || adds != 2 {
		t.Fatal("unbounded retry or duplicate submission")
	}
	in.Search.SkipKeys = nil
	if send("Different.Title", alias, articles) != "submitted" || adds != 3 {
		t.Fatal("allowing the original did not restore its alias")
	}
}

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
	for _, title := range []string{"The Movie 2025 1080p", "The Movie 2026 720p", "The Movie 2026 1080p 2160p", "The Movie 2026 S01E02 1080p", "The Movie 2026 1x02 1080p", "The Movie 2026 CAM 1080p", "Other The Movie 2026 1080p"} {
		if _, reason := matchMovie(q, savedConnection{}, adapter.Release{Title: title, Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: magnet}); reason == "" {
			t.Fatal(title)
		}
	}
	var adds atomic.Int32
	var duplicate atomic.Bool
	var uncertain atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/indexer" {
			switch r.URL.Query().Get("offset") {
			case "0":
				fmt.Fprint(w, `<rss><channel><response offset="0" total="4"/><item/><item><title>Other</title></item><item><title>Other</title></item></channel></rss>`)
				return
			case "3":
			default:
				t.Error("expected raw offset 3")
			}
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
	path := filepath.Join(t.TempDir(), "acquisition.json")
	s, _ := Open(path)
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
	if opts.PagesRead != 2 || len(opts.Items) != 1 || len(opts.Clients) != 1 || strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), hash) || adds.Load() != 0 {
		t.Fatal("bad preview")
	}
	in := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: q.Quality, ClientID: clientID, ClientRevision: 2, ReleaseID: opts.Items[0].ID}}
	if s.dispatch(ctx, in).Status != "blocked" {
		t.Fatal("stale client")
	}
	in.Selection.ClientRevision = 1
	t.Run("operator blocks reviewed submission after restart", func(t *testing.T) {
		t.Setenv("CASK_CLIENTS_READ_ONLY", "true")
		locked, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		clients := locked.movieEndpoints()
		if len(clients.Clients) != 0 || len(clients.DelugeQueues) != 1 || !locked.Connections().ClientsReadOnly {
			t.Fatal("expected an observable queue without submission access")
		}
		if got := locked.dispatch(ctx, in); got.Status != "blocked" || adds.Load() != 0 {
			t.Fatal("accepted an old approval while read-only", got.Status)
		}
	})
	duplicate.Store(true)
	if s.dispatch(ctx, in).Status != "blocked" || adds.Load() != 0 {
		t.Fatal("duplicate")
	}
	duplicate.Store(false)
	in.DispatchID, _ = ident.NewV7()
	submitted := s.dispatch(ctx, in)
	if submitted.Status != "submitted" || submitted.ClientBinding == "" || adds.Load() != 1 {
		t.Fatal("submission")
	}
	confirmed := in
	reopen := func() {
		var err error
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	lookup := func(in contract.MovieDispatch, authorized bool) contract.MovieResult {
		b, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "/v1/movie/receipt", bytes.NewReader(b))
		token := strings.Repeat("i", 40)
		if authorized {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, req)
		var result contract.MovieResult
		if !authorized {
			if w.Code != 401 && w.Code != 403 {
				t.Fatal("unauthenticated receipt", w.Code)
			}
		} else if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("receipt lookup", w.Code)
		}
		return result
	}
	lookup(in, false)
	if got := lookup(in, true); got.Status != "submitted" || got.Hash != hash || got.ClientBinding != submitted.ClientBinding || got.DispatchID != in.DispatchID {
		t.Fatal("lost receipt")
	}
	if got := s.dispatch(ctx, in); got.Hash != hash || adds.Load() != 1 {
		t.Fatal("replayed client write")
	}
	other := in
	other.Selection.ReleaseID = strings.Repeat("0", 64)
	if got := lookup(other, true); got.Status != "needs_review" || got.Hash != "" {
		t.Fatal("wrong release inherited receipt")
	}
	other = in
	other.Search.RequestID = "other"
	if got := s.dispatch(ctx, other); got.Status != "needs_review" || adds.Load() != 1 {
		t.Fatal("dispatch ID conflict")
	}
	uncertain.Store(true)
	in.DispatchID, _ = ident.NewV7()
	if got := s.dispatch(ctx, in); got.Status != "needs_review" || got.ReviewHash != hash || got.Hash != "" || adds.Load() != 2 {
		t.Fatal("ambiguous response")
	}
	ambiguous := in
	reopen()
	if got := s.dispatch(ctx, in); got.Status != "needs_review" || got.Hash != "" || got.ReviewHash != hash || got.DispatchID != in.DispatchID || got.ClientBinding != submitted.ClientBinding || adds.Load() != 2 {
		t.Fatal("uncertain submission retried")
	}
	other = in
	other.Selection.ReleaseID = strings.Repeat("0", 64)
	if got := lookup(other, true); got.ReviewHash != "" || got.DispatchID != "" {
		t.Fatal("wrong release inherited review")
	}
	in.DispatchID = ""
	for _, id := range []string{sourceID, clientID} {
		old, _ := s.connection(id)
		if err := s.Delete(id, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: old.Name, Kind: old.Kind, Enabled: true, URL: old.URL, Secret: old.Secret}}); err != nil {
			t.Fatal(err)
		}
		if s.dispatch(ctx, in).Status != "blocked" || adds.Load() != 2 {
			t.Fatal("recreated connection inherited a previous selection")
		}
		fresh, _, _ := s.movieOptions(ctx, q)
		in.Selection.ReleaseID = fresh.Items[0].ID
	}
	if s.transferFile(ctx, contract.TransferLookup{ClientID: clientID, ClientRevision: 1, Hash: hash, ClientBinding: submitted.ClientBinding}).Status != "changed" {
		t.Fatal("recreated client inherited a previous import")
	}
	if got := lookup(confirmed, true); got.Status != "needs_review" || got.Hash != "" {
		t.Fatal("recreated client inherited receipt")
	}
	if got := lookup(ambiguous, true); got.ReviewHash != "" || got.DispatchID != "" {
		t.Fatal("recreated client inherited review")
	}
}

func TestReceiptStorageFailurePreventsSubmission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path+".receipts", 0700); err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	got := s.submitTorrentOnce(contract.MovieDispatch{DispatchID: id}, savedConnection{}, "", func() contract.MovieResult {
		t.Fatal("wrote to client without a durable reservation")
		return contract.MovieResult{}
	})
	if got.Status != "blocked" || len(s.receipts) != 0 {
		t.Fatal("reservation should have failed")
	}
}

func TestCompletionRequiresExactClientAndCompleteVideo(t *testing.T) {
	var state atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			Method string
			Params []any
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("invalid request")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			w.Header().Set("Set-Cookie", "_session_id=test")
		case "web.connected":
		case "core.get_torrent_status":
			if rpc.Params[0] != strings.Repeat("a", 40) {
				t.Error("wrong torrent")
			}
			result = state.Load()
		default:
			t.Error("unexpected RPC")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer srv.Close()
	s, _ := Open("")
	client, _ := ident.NewV7()
	_, err := s.Put(client, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Deluge", Kind: "deluge", URL: srv.URL, Secret: "pass", Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	lookup := contract.TransferLookup{ClientID: client, ClientRevision: 2, Hash: strings.Repeat("a", 40)}
	if s.transferFile(t.Context(), lookup).Status != "changed" {
		t.Fatal("stale revision")
	}
	lookup.ClientRevision = 1
	state.Store(map[string]any{"is_finished": false, "state": "Paused", "progress": 37})
	if got := s.transferFile(t.Context(), lookup); got.Status != "waiting" || !got.Paused || got.ActiveProgress != nil {
		t.Fatal("paused Deluge transfer", got)
	}
	for _, tc := range []struct {
		progress int
		files    []string
		status   string
	}{
		{30, []string{"film.mkv"}, "waiting"},
		{100, []string{"film.mkv", "trailer.mp4"}, "ambiguous"},
		{100, []string{"notes.txt"}, "ambiguous"},
		{100, []string{"movie.MP4", "notes.txt"}, "ready"},
	} {
		files := []map[string]any{}
		for i, name := range tc.files {
			files = append(files, map[string]any{"index": i, "path": name, "size": 24})
		}
		state.Store(map[string]any{"is_finished": tc.progress == 100, "state": "Seeding", "progress": tc.progress, "save_path": "/done", "files": files, "file_progress": []float64{1, 1}})
		if got := s.transferFile(t.Context(), lookup); got.Status != tc.status {
			t.Fatalf("got %s want %s", got.Status, tc.status)
		}
	}
	lookup.Season, lookup.Episode = 1, 2
	for _, other := range []string{"Show.S01E01.mkv", "Show.S01E02.mkv"} {
		files := []map[string]any{{"index": 0, "path": "Show.1x02.mkv", "size": 30}, {"index": 1, "path": other, "size": 24}}
		state.Store(map[string]any{"is_finished": true, "state": "Seeding", "progress": 100, "save_path": "/done", "files": files, "file_progress": []float64{1, 1}})
		got := s.transferFile(t.Context(), lookup)
		if other == "Show.S01E01.mkv" && (got.Status != "ready" || got.Path != "Show.1x02.mkv") || other == "Show.S01E02.mkv" && got.Status != "ambiguous" {
			t.Fatal("Deluge episode identity", other, got)
		}
	}
}

func TestEpisodeMatching(t *testing.T) {
	q := contract.MovieSearch{TMDBID: 9, Title: "A Show", Year: "2024", Season: 2, Episode: 7, Quality: "1080p", RequestID: "test"}
	size, seeds := int64(500<<20), 10
	r := adapter.Release{TMDBID: 9, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("e", 40), SizeBytes: &size, Seeders: &seeds}
	if releaseQuery(q) != "A Show S02E07" {
		t.Fatal("wrong search")
	}
	for name, want := range map[string]bool{
		"A.Show.2x07.1080p.WEB":            true,
		"A Show (2024) 02X07 1080p":        true,
		"A Show S2E7 1080p":                true,
		"A.Show.2x07-08.1080p":             false,
		"A.Show.2x07.S02E07.1080p":         false,
		"A.Show.2x07.2x08.1080p":           false,
		"A.Show.2023.2x07.1080p":           false,
		"A.Show.2x07.720p":                 false,
		"A.Show.S02E07.1080p.WEB":          true,
		"A Show (2024) S02E07 Pilot 1080p": true,
		"A.Show.2023.S02E07.1080p":         false,
		"A.Show.S02E08.1080p":              false,
		"A.Show.S02E07E08.1080p":           false,
		"A.Show.S02E07-E08.1080p":          false,
		"A.Show.S02E07-08.1080p":           false,
		"A.Show.S02E07.S02E08.1080p":       false,
		"A.Show.S02E07.S02E08E09.1080p":    false,
		"A.Show.S02E07.2x08.1080p":         false,
		"A.Show.S02E07.Sample.1080p":       false,
		"A.Show.S02E07.720p":               false,
		"A.Show.S02.COMPLETE.1080p":        false,
		"Another.Show.S02E07.1080p":        false,
	} {
		r.Title = name
		if _, reason := matchMovie(q, savedConnection{}, r); (reason == "") != want {
			t.Errorf("%s rejection=%q", name, reason)
		}
	}
}

func TestUnlabelledBoxEligibility(t *testing.T) {
	rule := &contract.MovieRule{CopyToLibrary: true, QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 50}}
	q := contract.MovieSearch{Title: "A Show", Year: "2025", Season: 2, Episode: 1, TMDBID: 4, Quality: "1080p", SeasonPack: true, PackFirstSeason: 2, PackLastSeason: 4, Rule: rule}
	size, seeds := int64(2<<30), 12
	r := adapter.Release{SizeBytes: &size, Seeders: &seeds, Protocol: "torrent", InfoHash: strings.Repeat("a", 40), TorrentURL: "/file", TMDBID: 4, Title: "A.Show.Complete.Series.1080p.WEB"}
	if _, reason := matchMovie(q, savedConnection{}, r); reason == "" {
		t.Fatal("no inspection authorization")
	}
	q.BoxEpisodeCounts = []int{2, 1}
	if validTarget(q) {
		t.Fatal("missing season counts")
	}
	q.BoxEpisodeCounts = []int{2, 1, 1}
	for _, title := range []string{"A.Show.Complete.Series.1080p.WEB", "A.Show.2025.Box.Set.1080p", "A.Show.1080p.WEB"} {
		r.Title = title
		hit, reason := matchMovie(q, savedConnection{}, r)
		if reason != "" || !hit.inspectBox || hit.VerifiedBoxSet {
			t.Fatal(title, reason)
		}
	}
	for _, title := range []string{"A.Show.S02.Complete.1080p", "A.Show.Complete.S05.1080p", "A.Show.2020.Box.Set.1080p", "A.Show.S02E02.1080p", "A.Show.Complete.Series.Part.1.1080p", "A.Show.720p"} {
		r.Title = title
		if _, reason := matchMovie(q, savedConnection{}, r); reason == "" {
			t.Fatal(title)
		}
	}
	r.Title = "A.Show.S02-S04.Complete.1080p"
	if hit, reason := matchMovie(q, savedConnection{}, r); reason != "" || hit.inspectBox {
		t.Fatal("labelled packs must not incur more tracker reads", reason)
	}
	t.Run("explicit title matching verifies labelled torrents too", func(t *testing.T) {
		named := q
		named.BoxTitleKeys = make([]string, 3)
		if validTarget(named) {
			t.Fatal("accepted incomplete title list")
		}
		named.BoxTitleKeys = make([]string, 4)
		if hit, reason := matchMovie(named, savedConnection{}, r); reason != "" || !hit.inspectBox || hit.VerifiedBoxSet {
			t.Fatal("skipped inspection", reason)
		}
		magnet := r
		magnet.TorrentURL = ""
		magnet.Magnet = "magnet:?xt=urn:btih:" + r.InfoHash
		if _, reason := matchMovie(named, savedConnection{}, magnet); reason != "protocol" {
			t.Fatal("accepted magnet without file proof", reason)
		}
	})
	r.Title = "A.Show.Complete.1080p"
	r.TMDBID = 0
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "missing_id" {
		t.Fatal("no provider identity", reason)
	}
	r.TMDBID = 4
	r.TorrentURL = ""
	r.Magnet = "magnet:?xt=urn:btih:" + r.InfoHash
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "protocol" {
		t.Fatal("magnet with no file manifest", reason)
	}
}

func TestSeasonPackScope(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2025", Season: 2, Episode: 3, TMDBID: 4, Quality: "1080p", SeasonPack: true}
	if releaseQuery(q) != "A Show S02" {
		t.Fatal(releaseQuery(q))
	}
	size, seeds := int64(1<<30), 10
	r := adapter.Release{SizeBytes: &size, Seeders: &seeds, Protocol: "torrent", Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)}
	for title, want := range map[string]bool{
		"A.Show.S02.COMPLETE.1080p.WEB": true, "A.Show.2025.S02.1080p": true,
		"A.Show.S02E03.1080p": false, "A.Show.S02.E03.1080p": false,
		"A.Show.S02.S03.1080p": false, "A.Show.S02.Part.1.1080p": false,
		"A.Show.S02.Sample.1080p": false, "A.Show.S02.03.1080p": false,
	} {
		r.Title = title
		_, reason := matchMovie(q, savedConnection{}, r)
		if (reason == "") != want {
			t.Error(title, reason)
		}
	}
}

func TestIndexerEpisodeQuery(t *testing.T) {
	for _, tc := range []struct {
		format               string
		season, episode, end int
		pack                 bool
		want                 string
	}{
		{"", 1, 2, 0, false, "S01E02"},
		{"1x02", 1, 2, 0, false, "1x02"},
		{"01x02", 1, 2, 0, false, "01x02"},
		{"1x02", 0, 9, 0, false, "0x09"},
		{"01x02", 99, 99, 0, false, "99x99"},
		{"1x02", 100, 3, 0, false, "S100E03"},
		{"1x02", 3, 100, 0, false, "S03E100"},
		{"1x02", 1, 2, 3, false, "S01E02"},
		{"1x02", 1, 2, 0, true, "S01"},
		{"1x02", 0, 0, 0, false, "2024"},
	} {
		var c savedConnection
		c.EpisodeQuery = tc.format
		q := contract.MovieSearch{Title: "Test", Year: "2024", Season: tc.season, Episode: tc.episode, EpisodeEnd: tc.end, SeasonPack: tc.pack}
		if got := c.indexerQuery(q); got != "Test "+tc.want {
			t.Errorf("%+v got %q", tc, got)
		}
	}
}

func TestStructuredTVSearch(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		season, episode, end           int
		pack                           bool
		label, wantSeason, wantEpisode string
	}{
		{"episode", 1, 2, 0, false, "S01E02", "1", "2"},
		{"special", 0, 3, 0, false, "S00E03", "0", "3"},
		{"season", 2, 3, 0, true, "S02.COMPLETE", "2", ""},
		{"combined", 3, 1, 2, false, "S03E01E02", "3", "1"},
		{"movie", 0, 0, 0, false, "2024", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				p := r.URL.Query()
				mode, title, cat := "tvsearch", "Test & Co", "5000,5040,5070"
				if tc.episode == 0 {
					mode, title, cat = "search", "Test & Co 2024", "2000,2040"
				}
				if p.Get("t") != mode || p.Get("q") != title || p.Get("season") != tc.wantSeason || p.Has("season") != (tc.wantSeason != "") || p.Get("ep") != tc.wantEpisode || p.Has("ep") != (tc.wantEpisode != "") || p.Get("cat") != cat || p.Get("limit") != "50" || p.Get("offset") != "0" {
					t.Error("incorrect search parameters")
				}
				fmt.Fprint(w, "<rss><channel>")
				for i, label := range []string{tc.label, "S09E99"} {
					fmt.Fprintf(w, `<item><title>Test &amp; Co.%s.1080p.WEB</title><link>magnet:?xt=urn:btih:%s</link><size>1500000000</size><attr name="seeders" value="5"/></item>`, label, strings.Repeat(fmt.Sprint(i+1), 40))
				}
				fmt.Fprint(w, "</channel></rss>")
			}))
			defer srv.Close()
			s, err := Open("")
			if err != nil {
				t.Fatal(err)
			}
			id, _ := ident.NewV7()
			c, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{
				Kind: "torznab", Name: "TV", URL: srv.URL, Enabled: true, MovieCategory: 2000, SeriesCategory: 5000, AdditionalMovieCategories: []int{2040}, AdditionalSeriesCategories: []int{5070, 5040}, EpisodeQuery: "tvsearch",
			}})
			if err != nil || c.EpisodeQuery != "tvsearch" {
				t.Fatal(c, err)
			}
			opts, _, _ := s.movieOptions(t.Context(), contract.MovieSearch{Title: "Test & Co", Year: "2024", TMDBID: 1, Quality: "1080p", RequestID: "test", Season: tc.season, Episode: tc.episode, EpisodeEnd: tc.end, SeasonPack: tc.pack})
			if calls.Load() != 1 || len(opts.Items) != 1 || !strings.Contains(opts.Items[0].Title, tc.label) {
				t.Fatal(calls.Load(), opts)
			}
		})
	}
}

func TestDailyParts(t *testing.T) {
	q := contract.MovieSearch{Title: "News", Year: "2001", TMDBID: 99, Quality: "1080p", Season: 1, Episode: 8, AirDate: "2025-01-02", DailyPart: 2}
	size, seeds := int64(250000000), 4
	for _, part := range []string{"Part.2", "Pt02", "Part.1", "", "Part.1-2"} {
		r := adapter.Release{Title: "News.2025.01.02." + part + ".1080p.WEB", Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
		if _, reason := matchMovie(q, savedConnection{}, r); (reason == "") != (part == "Part.2" || part == "Pt02") {
			t.Fatal(part, reason)
		}
	}
	q.AirDate = ""
	if validTarget(q) {
		t.Fatal("part without air date")
	}
}

func TestDailyRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "Night News", Year: "2001", TMDBID: 99, Quality: "1080p", Season: 10, Episode: 7, AirDate: "2025-06-01"}
	c := savedConnection{}
	for _, format := range []string{"", "1x02", "01x02", "tvsearch"} {
		c.EpisodeQuery = format
		if c.indexerQuery(q) != "Night News 2025.06.01" {
			t.Fatal("wrong daily query", format)
		}
	}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Title: "Night.News.2025-06-01.1080p.WEB", Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if _, reason := matchMovie(q, c, r); reason != "" {
		t.Fatal(reason)
	}
	for _, title := range []string{"Night News S10E07 1080p", "Night News 2025.06.01 S10E07 1080p", "Night News 2025.06.01 CAM 1080p", "Night News 2025.06.02 1080p"} {
		r.Title = title
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Error("accepted", title)
		}
	}
	for _, change := range []func(*contract.MovieSearch){func(p *contract.MovieSearch) { p.AirDate = "2025-02-30" }, func(p *contract.MovieSearch) { p.Season = 0 }, func(p *contract.MovieSearch) { p.EpisodeEnd = 16 }, func(p *contract.MovieSearch) { p.SeasonPack = true }} {
		v := q
		change(&v)
		if validTarget(v) {
			t.Fatal("accepted bad daily search", v)
		}
	}
}

func TestAbsoluteRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 2, Episode: 3, Absolute: 15}
	c := savedConnection{}
	for _, format := range []string{"", "tvsearch", "01x02", "1x02"} {
		c.EpisodeQuery = format
		if c.indexerQuery(q) != "A Show 15" {
			t.Fatal(format)
		}
	}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Title: "[Fans] A Show - 015v2 [1080p WEB]", Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if _, reason := matchMovie(q, c, r); reason != "" {
		t.Fatal(reason)
	}
	for _, r.Title = range []string{"A Show - 16 [1080p]", "A Show - 015 - 016 [1080p]", "Another Show - 15 [1080p]", "A Show - 15 [720p]", "A Show S02E03 1080p"} {
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal(r.Title)
		}
	}
	for _, change := range []func(*contract.MovieSearch){func(q *contract.MovieSearch) { q.EpisodeEnd = 4 }, func(q *contract.MovieSearch) { q.SeasonPack = true }, func(q *contract.MovieSearch) { q.Absolute = 10000 }, func(q *contract.MovieSearch) { q.AirDate = "2026-01-01" }, func(q *contract.MovieSearch) { q.Season = 0 }} {
		v := q
		change(&v)
		if validTarget(v) {
			t.Fatal(v)
		}
	}
}

func TestReorderedAbsoluteEpisode(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 1, Episode: 3, Absolute: 1}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Title: "A Show - 001 [1080p WEB]", Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "" {
		t.Fatal(reason)
	}
	q.SeasonPack, q.AbsoluteEnd = true, 5
	if validTarget(q) {
		t.Fatal("accepted reordered batch")
	}
}

func TestAbsoluteSeasonPack(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 2, Episode: 2, Absolute: 14, AbsoluteEnd: 15, SeasonPack: true}
	c := savedConnection{}
	c.EpisodeQuery = "tvsearch"
	if !validTarget(q) || c.indexerQuery(q) != "A Show 13-15" {
		t.Fatal(q)
	}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Title: "[Fans] A Show - 013-015 [Batch] [1080p WEB]", Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if _, reason := matchMovie(q, c, r); reason != "" {
		t.Fatal(reason)
	}
	for _, r.Title = range []string{"A Show - 14-15 1080p", "A Show - 13-16 1080p", "A Show - 13-15 720p", "A Show S02 1080p", "Another Show - 13-15 1080p", "A Show - 14 1080p"} {
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal(r.Title)
		}
	}
	q.AbsolutePackStart = 14
	r.Title = "A Show - 014-015 [Batch] [1080p WEB]"
	if _, reason := matchMovie(q, c, r); reason != "" || !validTarget(q) || c.indexerQuery(q) != "A Show 14-15" {
		t.Fatal(q, reason)
	}
	r.Title = "A Show - 013-015 [Batch] [1080p WEB]"
	if _, reason := matchMovie(q, c, r); reason == "" {
		t.Fatal("accepted a larger batch")
	}
	for _, q.AbsolutePackStart = range []int{12, 15, 16} {
		if validTarget(q) {
			t.Fatal(q)
		}
	}
	q.AbsolutePackStart = 0
	for _, q.AbsoluteEnd = range []int{0, 13, 263, 10000} {
		if validTarget(q) {
			t.Fatal(q)
		}
	}
}

func TestMovieEditionMatching(t *testing.T) {
	q := contract.MovieSearch{Title: "Final Cut", Year: "2020", Quality: "1080p", MovieEdition: "extended", TMDBID: 42}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	for _, suffix := range []string{"Extended", "Theatrical", "Extended.Final.Cut", "", "Unrated"} {
		r.Title = "Final.Cut.2020." + suffix + ".1080p.WEB"
		_, reason := matchMovie(q, savedConnection{}, r)
		if suffix == "Extended" && reason != "" || suffix != "Extended" && reason != "edition" {
			t.Fatal(suffix, reason)
		}
	}
	q.Season, q.Episode = 1, 1
	if validTarget(q) {
		t.Fatal("edition on a series")
	}
}

func TestMappedBatchRequiresExactBounds(t *testing.T) {
	q := contract.MovieSearch{Title: "Show", Year: "2020", TMDBID: 40, Season: 2, Episode: 2, Absolute: 15, AbsolutePackStart: 13, AbsoluteEnd: 16, SeasonPack: true}
	if validTarget(q) {
		t.Fatal("accepted an unreviewed gap")
	}
	q.MappedBatch = true
	if !validTarget(q) || releaseQuery(q) != "Show 13-16" {
		t.Fatal(q)
	}
	for _, q.AbsolutePackStart = range []int{-1, 0, 16} {
		if validTarget(q) {
			t.Fatal(q)
		}
	}
}

func TestReorderedBatchQuery(t *testing.T) {
	q := contract.MovieSearch{Title: "Show", Year: "2020", TMDBID: 40, Season: 1, Episode: 4, Absolute: 1, AbsolutePackStart: 1, AbsoluteEnd: 3, SeasonPack: true, MappedBatch: true}
	if !validTarget(q) || releaseQuery(q) != "Show 01-03" {
		t.Fatal(q)
	}
	q.MappedBatch = false
	if validTarget(q) {
		t.Fatal("accepted unverified inversion")
	}
}

func TestDailyCombinedRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "News", Year: "2001", TMDBID: 42, Quality: "1080p", Season: 1, Episode: 7, EpisodeEnd: 8, DailyPart: 1, AirDate: "2025-01-02"}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if !validTarget(q) || releaseQuery(q) != "News 2025.01.02" {
		t.Fatal(q)
	}
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"Parts.1-2", true}, {"S01E07-E08", true}, {"Part.1", false}, {"Parts.1-3", false}, {"S01E06E07", false}, {"", false},
	} {
		r.Title = "News.2025.01.02." + tc.name + ".1080p.WEB"
		if _, why := matchMovie(q, savedConnection{}, r); (why == "") != tc.ok {
			t.Fatal(tc, why)
		}
	}
}

func TestMultiSeasonRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 3, Episode: 1, SeasonPack: true, PackFirstSeason: 2, PackLastSeason: 3}
	c := savedConnection{}
	c.EpisodeQuery = "tvsearch"
	if !validTarget(q) || c.indexerQuery(q) != "A Show S02-S03" {
		t.Fatal(q)
	}
	size, seeds := int64(250000000), 4
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	for _, r.Title = range []string{"A.Show.S02-S03.COMPLETE.1080p.WEB", "A Show 2020 S02-S03 1080p", "A Show Seasons 2–3 1080p", "A.Show.S02-03.COMPLETE.1080p", "A Show Season 2 to Season 3 1080p", "A Show S2 - S3 1080p"} {
		if _, reason := matchMovie(q, c, r); reason != "" {
			t.Fatal(r.Title, reason)
		}
	}
	for _, r.Title = range []string{"A Show S02 1080p", "A Show S02-S04 1080p", "A Show S01-S03 1080p", "A Show S02-S03E01 1080p", "A Show S02-S03 S04 1080p", "A Show 2021 S02-S03 1080p", "A Show S02-S03 Part 1 1080p", "A Show S02-03 1080p", "A Show S02-03-04 COMPLETE 1080p", "A Show Seasons 02-03 and 04 1080p", "A Show S02 to 03 E06 1080p", "A Show Seasons 2 3 1080p", "A Show 2-3 1080p", "A Show S02-03 Seasons 4-5 1080p"} {
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal(r.Title)
		}
	}
	q.Season = 1
	if validTarget(q) {
		t.Fatal("accepted episode outside pack")
	}
	q.Season, q.PackFirstSeason, q.PackLastSeason = 2, 0, 0
	for _, r.Title = range []string{"A Show S02-S03 1080p", "A Show S02 to 03 1080p", "A Show S02-03 1080p"} {
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal("single-season search matched a multi-season pack", r.Title)
		}
	}
}

func TestListedSeasonRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 4, Episode: 1, SeasonPack: true, PackFirstSeason: 2, PackLastSeason: 4, PackSeasons: []int{2, 4}}
	size, seeds := int64(250000000), 4
	c := savedConnection{}
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	if !validTarget(q) || c.indexerQuery(q) != "A Show S02+S04" {
		t.Fatal(q)
	}
	for _, label := range []string{"S02+S04", "S04+S02", "S2, S4", "2020 S02 & S04", "S02.and.S04", "Seasons 2 and 4", "Seasons.02+04"} {
		r.Title = "A Show " + label + " COMPLETE 1080p WEB"
		if _, reason := matchMovie(q, c, r); reason != "" {
			t.Fatal(label, reason)
		}
		other := q
		other.PackSeasons = nil
		if _, reason := matchMovie(other, c, r); reason == "" {
			t.Fatal("range matched list", label)
		}
		other.PackFirstSeason, other.PackLastSeason, other.Season = 0, 0, 2
		if _, reason := matchMovie(other, c, r); reason == "" {
			t.Fatal("single matched list", label)
		}
	}
	for _, label := range []string{"S02-S04", "S02+04", "S02 S04", "S02+S03+S04", "S02+S04+S05", "S02+S04-S05", "S02+S04 E01", "S04+S02+S04", "S02+S04+S04", "S02+S04E02", "2021 S02+S04", "Seasons 2 to 4", "S02+S04 Part 1", "S02+S04 + 5"} {
		r.Title = "A Show " + label + " COMPLETE 1080p WEB"
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal(label)
		}
	}
	for _, q.PackSeasons = range [][]int{{2}, {4, 2}, {2, 2, 4}, {2, 5}, {1, 2, 4}, {2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}} {
		if validTarget(q) {
			t.Fatal(q)
		}
	}
	q.Season, q.PackSeasons = 3, []int{2, 4}
	if validTarget(q) {
		t.Fatal("excluded season accepted")
	}
}

func TestMixedSeasonRelease(t *testing.T) {
	q := contract.MovieSearch{Title: "A Show", Year: "2020", TMDBID: 40, Quality: "1080p", Season: 3, Episode: 1, SeasonPack: true, PackFirstSeason: 2, PackLastSeason: 6, PackSeasons: []int{2, 3, 4, 6}}
	size, seeds := int64(250000000), 4
	c := savedConnection{}
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}
	for _, label := range []string{"S02-S04+S06", "S06 & S02-S04", "Seasons 6 and 2 to 4", "2020 Seasons 2–3, 4, 6", "S02+S03-S04+S06", "S06+S04+S02+S03"} {
		r.Title = "A Show " + label + " COMPLETE 1080p WEB"
		if _, reason := matchMovie(q, c, r); reason != "" {
			t.Fatal(label, reason)
		}
		other := q
		other.PackSeasons = nil
		if _, reason := matchMovie(other, c, r); reason == "" {
			t.Fatal("range matched mixed label", label)
		}
	}
	for _, label := range []string{"S02-S04+S05", "S02-S04+S04+S06", "S02-S04+S06E02", "S02-S04+S06-S06", "S06+S04-S02", "S02-S06", "S02-04+S06", "S02-S04 + 06", "Seasons 2-4 and 6-7", "S02-S04+S06 Part 1", "S02-S04+S06 S07", "S02-S04+S06-07", "S02-S04+S06-S999"} {
		r.Title = "A Show " + label + " COMPLETE 1080p WEB"
		if _, reason := matchMovie(q, c, r); reason == "" {
			t.Fatal(label)
		}
	}
}

func TestMultiSeasonSearchFallback(t *testing.T) {
	for _, tc := range []struct {
		name, first                      string
		budget, calls, hits, unavailable int
	}{
		{"exact", "S02-S03", 1, 1, 1, 0},
		{"wrong range", "S02-S04", 2, 2, 1, 0},
		{"empty", "", 2, 2, 1, 0},
		{"limited", "", 1, 1, 0, 1},
		{"unavailable", "error", 2, 1, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				p := r.URL.Query()
				if p.Get("t") != "search" || p.Has("season") || p.Has("ep") || p.Get("cat") != "5000" || p.Get("limit") != "50" {
					t.Error("unexpected TV query")
				}
				label := tc.first
				if calls.Add(1) == 1 {
					if p.Get("q") != "Test S02-S03" {
						t.Error("expected exact query first")
					}
					if label == "error" {
						http.Error(w, "fixture", http.StatusBadRequest)
						return
					}
				} else {
					if p.Get("q") != "Test" {
						t.Error("expected title query")
					}
					label = "Seasons.2-3"
				}
				fmt.Fprint(w, "<rss><channel>")
				if label != "" {
					fmt.Fprintf(w, `<item><title>Test.%s.1080p.WEB</title><link>magnet:?xt=urn:btih:%s</link><size>1500000000</size><attr name="seeders" value="5"/></item>`, label, strings.Repeat("a", 40))
				}
				fmt.Fprint(w, "</channel></rss>")
			}))
			defer srv.Close()
			s, err := Open("")
			if err != nil {
				t.Fatal(err)
			}
			id, _ := ident.NewV7()
			_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torznab", Name: "TV", URL: srv.URL, Enabled: true, SeriesCategory: 5000, EpisodeQuery: "tvsearch", HourlyQueries: tc.budget}})
			if err != nil {
				t.Fatal(err)
			}
			opts, _, _ := s.movieOptions(t.Context(), contract.MovieSearch{Title: "Test", Year: "2024", TMDBID: 1, Quality: "1080p", RequestID: "preview", Season: 2, Episode: 1, SeasonPack: true, PackFirstSeason: 2, PackLastSeason: 3})
			if int(calls.Load()) != tc.calls || len(opts.Items) != tc.hits || opts.Unavailable != tc.unavailable {
				t.Fatal(calls.Load(), opts)
			}
		})
	}
}

func TestNativeSearchPaging(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		calls, hits, unavailable int
		limited                  bool
	}{
		{"structured", 2, 1, 0, false},
		{"quota", 1, 0, 1, false},
		{"throttle", 2, 0, 1, false},
		{"repeated", 2, 0, 0, true},
		{"no progress", 1, 0, 0, true},
		{"wrong offset", 2, 0, 1, false},
		{"cap", 10, 0, 0, true},
		{"cap with matches", 10, 10, 0, true},
		{"filtered", 2, 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				p := r.URL.Query()
				n := int(calls.Add(1)) - 1
				if p.Get("t") != "tvsearch" || p.Get("q") != "Show" || p.Get("season") != "2" || p.Get("ep") != "1" || p.Get("offset") != fmt.Sprint(n) || p.Get("limit") != "50" || p.Get("cat") != "5000" {
					t.Error("lost structured query or wrong offset")
				}
				if n == 1 && tc.name == "throttle" {
					w.Header().Set("Retry-After", "60")
					w.WriteHeader(429)
					return
				}
				offset := n
				if tc.name == "wrong offset" {
					offset = 0
				}
				total := 200
				if tc.name == "structured" || tc.name == "filtered" {
					total = 2
				}
				fmt.Fprintf(w, `<rss><channel><response total="%d" offset="%d"/>`, total, offset)
				switch {
				case tc.name == "quota" || tc.name == "throttle" || tc.name == "cap with matches" || tc.name == "wrong offset":
					fmt.Fprintf(w, `<item><guid>%d</guid><title>Show.S02E01.1080p.WEB</title><link>magnet:?xt=urn:btih:%040x</link><size>1500000000</size><attr name="seeders" value="%d"/></item>`, n, n+1, n+5)
				case tc.name == "no progress":
				case n == 0 && tc.name == "filtered":
					fmt.Fprint(w, "<item/>")
				case n == 0 || tc.name == "cap" || tc.name == "repeated":
					if tc.name == "repeated" {
						n = 0
					}
					fmt.Fprintf(w, "<item><guid>%d</guid><title>Wrong episode</title></item>", n)
				default:
					fmt.Fprintf(w, `<item><title>Show.S02E01.1080p.WEB</title><link>magnet:?xt=urn:btih:%s</link><size>1500000000</size><attr name="seeders" value="5"/></item>`, strings.Repeat("a", 40))
				}
				fmt.Fprint(w, "</channel></rss>")
			}))
			defer server.Close()
			s, err := Open("")
			if err != nil {
				t.Fatal(err)
			}
			id, _ := ident.NewV7()
			budget := 20
			if tc.name == "quota" {
				budget = 1
			}
			_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Kind: "torznab", Name: "TV", URL: server.URL, Enabled: true, SeriesCategory: 5000, EpisodeQuery: "tvsearch", HourlyQueries: budget}})
			if err != nil {
				t.Fatal(err)
			}
			q := contract.MovieSearch{Title: "Show", Year: "2024", TMDBID: 1, Quality: "1080p", RequestID: "preview", Season: 2, Episode: 1}
			if tc.name == "quota" || tc.name == "throttle" {
				q.RequestID = "background"
				q.Rule = &contract.MovieRule{SourceBinding: s.state.Connections[0].binding(), QualityLimits: contract.QualityLimits{Quality: q.Quality, MinSeeders: 1, MinMiB: 10, MaxGiB: 8}}
			}
			opts, targets, _ := s.movieOptions(t.Context(), q)
			if len(targets) != tc.hits || tc.name == "cap with matches" && (len(opts.Items) == 0 || opts.Items[0].Seeders != 14) {
				t.Fatal("incorrect ranked targets", len(targets), opts)
			}
			if int(calls.Load()) != tc.calls || len(opts.Items) != tc.hits || opts.Unavailable != tc.unavailable || opts.SearchLimited != tc.limited || s.Connections().Items[0].QueriesUsed != tc.calls {
				t.Fatal(calls.Load(), opts)
			}
			if q.Rule != nil && opts.QueryRetryAt == "" {
				t.Fatal("missing retry deadline")
			}
			if tc.name == "repeated" && (len(opts.Skipped) != 1 || opts.Skipped[0].Count != 1) {
				t.Fatal("double counted listings")
			}
		})
	}
}

func TestManualPreviewKeepsTopMatchesPerSource(t *testing.T) {
	var opts contract.MovieOptions
	targets := map[string]releaseTarget{}
	for i := range 53 {
		id := fmt.Sprint(i)
		var target releaseTarget
		target.source.ID = "first"
		if i == 52 {
			target.source.ID = "second"
		}
		targets[id] = target
		opts.Items = append(opts.Items, contract.MovieCandidate{ID: id})
	}
	limitManualPreview(&opts, targets)
	if opts.EligibleCount != 53 || len(opts.Items) != 51 || opts.Items[49].ID != "49" || opts.Items[50].ID != "52" {
		t.Fatal(opts)
	}
}

func TestManualSearchIsolatesLateFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") != "0" {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, "<rss><channel>")
		if r.URL.Path == "/broken" {
			fmt.Fprint(w, `<response offset="0" total="2"/>`)
		}
		// Both sources list the same torrent. Only the healthy source
		// should participate in deduplication or retain a private target.
		fmt.Fprint(w, `<item><title>Film.2025.1080p.WEB</title><link>magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa</link><size>1500000000</size><attr name="seeders" value="5"/></item></channel></rss>`)
	}))
	defer server.Close()
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"healthy", "broken"} {
		id, _ := ident.NewV7()
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: name, Kind: "torznab", URL: server.URL + "/" + name, Enabled: true}}); err != nil {
			t.Fatal(err)
		}
	}
	opts, targets, _ := s.movieOptions(t.Context(), contract.MovieSearch{Title: "Film", Year: "2025", Quality: "1080p", RequestID: "preview"})
	if opts.Unavailable != 1 || opts.PagesRead != 2 || len(opts.Items) != 1 || opts.Items[0].Source != "healthy" || len(targets) != 1 || targets[opts.Items[0].ID].source.Name != "healthy" {
		t.Fatal(opts)
	}
}

func TestDeepNativeSearch(t *testing.T) {
	var calls atomic.Int32
	var failLast atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1)) - 1
		if r.URL.Query().Get("offset") != fmt.Sprint(n*50) || r.URL.Query().Get("limit") != "50" {
			t.Error("wrong raw page offset", n)
		}
		if failLast.Load() && n == 99 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprintf(w, `<rss><channel><response total="5000" offset="%d"/>`, n*50)
		for i := 1; i <= 50; i++ {
			id := n*50 + i
			fmt.Fprintf(w, `<item><guid>%d</guid><title>Show.S02E01.1080p.WEB</title><link>magnet:?xt=urn:btih:%040x</link><size>1500000000</size><attr name="seeders" value="%d"/></item>`, id, id, id)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	cfg := contract.AcquisitionConnectionConfig{Kind: "torznab", Name: "Test", Enabled: true, URL: srv.URL, FeedPages: 2}
	for _, depth := range []int{-1, 101} {
		cfg.SearchPages = depth
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err == nil {
			t.Fatal("invalid search depth", depth)
		}
	}
	cfg.SearchPages = 100
	cfg.Kind = "deluge"
	cfg.FeedPages = 0
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err == nil {
		t.Fatal("client accepted search depth")
	}
	cfg.Kind = "torznab"
	cfg.FeedPages = 2
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: cfg}); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := s.state.Connections[0]
	if c.SearchPages != 100 || c.FeedPages != 2 {
		t.Fatal("limits not independent after restart")
	}
	rule := &contract.MovieRule{SourceBinding: c.binding(), QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8}}
	q := contract.MovieSearch{Title: "Show", Year: "2024", TMDBID: 1, Quality: "1080p", RequestID: "preview", Season: 2, Episode: 1, Rule: rule}
	payload, _ := json.Marshal(contract.MovieDispatch{Search: q})
	req := httptest.NewRequest("POST", "/v1/movie/preview?top=4", bytes.NewReader(payload))
	token := strings.Repeat("i", 40)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.Handler(token).ServeHTTP(rec, req)
	var opts contract.MovieOptions
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &opts) != nil || opts.PagesRead != 100 || opts.EligibleCount != 5000 || opts.SearchLimited || len(opts.Items) != 4 || opts.Items[0].Seeders != 5000 || opts.Items[3].Seeders != 4997 || rec.Body.Len() > 8192 {
		t.Fatalf("ranked response status=%d bytes=%d pages=%d eligible=%d rows=%d", rec.Code, rec.Body.Len(), opts.PagesRead, opts.EligibleCount, len(opts.Items))
	}
	failLast.Store(true)
	calls.Store(0)
	opts, targets, _ := s.movieOptions(t.Context(), q)
	if calls.Load() != 100 || opts.PagesRead != 99 || opts.Unavailable != 1 || len(opts.Items) != 0 || len(targets) != 0 {
		t.Fatal("retained partial results after last page failure", calls.Load(), opts.PagesRead)
	}
}
