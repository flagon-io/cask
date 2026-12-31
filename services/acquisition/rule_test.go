package acquisition

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestRelistedReleaseAcrossSources(t *testing.T) {
	size, seeds := int64(1<<30), 15
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10}}
	for _, protocol := range []string{"torrent", "usenet"} {
		t.Run(protocol, func(t *testing.T) {
			q := contract.MovieSearch{RequestID: "old", Title: "Show", Year: "2026", TMDBID: 33, Season: 1, Episode: 3, Quality: "1080p", Rule: rule}
			item := adapter.Release{Identity: "first", Title: "Show.S01E03.1080p.WEB", Protocol: protocol, SizeBytes: &size, Seeders: &seeds}
			if protocol == "torrent" {
				item.Magnet = "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)
			} else {
				item.NZBURL = "https://source.invalid/old"
			}
			old, reason := matchMovie(q, savedConnection{}, item)
			if reason != "" || old.ReleaseKey == "" {
				t.Fatal("missing first identity", reason)
			}
			other := savedConnection{}
			other.ID, _ = ident.NewV7()
			item.Identity = "second"
			item.Title = "Show S01E03 1080p WEB"
			if protocol == "torrent" {
				item.Title += " RETAIL"
				item.Magnet = ""
				item.TorrentURL = "https://second.invalid/file"
				item.InfoHash = strings.Repeat("a", 40)
			} else {
				item.NZBURL = "https://second.invalid/new"
			}
			q.RequestID = "new"
			q.ReleaseScope = "old"
			q.SkipKeys = []string{old.ReleaseKey}
			for _, mode := range []string{"automatic", "preview", "manual"} {
				check := q
				if mode == "preview" {
					check.RequestID = "preview"
				}
				if mode == "manual" {
					check.Rule = nil
				}
				if _, reason := matchMovie(check, other, item); reason != "previously_skipped" {
					t.Fatal(mode, reason)
				}
			}
			if protocol == "torrent" {
				item.InfoHash = strings.Repeat("b", 40)
			} else {
				item.Title += " REPACK"
			}
			if hit, reason := matchMovie(q, other, item); reason != "" || hit.ReleaseKey == old.ReleaseKey {
				t.Fatal("alternative rejected", reason)
			}
			q.Rule = nil
			if hit, reason := matchMovie(q, other, item); reason != "" || hit.ReleaseKey != "" {
				t.Fatal("manual search leaked release identity", reason)
			}
		})
	}
}

func TestSeasonPackRelistingAcrossLeaders(t *testing.T) {
	size, seeds := int64(1<<30), 16
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 12}}
	for _, protocol := range []string{"torrent", "usenet"} {
		t.Run(protocol, func(t *testing.T) {
			q := contract.MovieSearch{RequestID: "leader", SeasonPack: true, Title: "Show", Year: "2026", TMDBID: 33, Season: 1, Episode: 1, Quality: "1080p", Rule: rule}
			release := adapter.Release{Title: "Show.S01.COMPLETE.1080p.WEB", SizeBytes: &size, Seeders: &seeds, Protocol: protocol}
			if protocol == "torrent" {
				release.Magnet = "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)
			} else {
				release.NZBURL = "https://source.invalid/first"
			}
			first, reason := matchMovie(q, savedConnection{}, release)
			if reason != "" || first.ReleaseKey == "" {
				t.Fatal(reason)
			}
			q.SkippedPacks = []contract.PackExclusion{{Scope: q.RequestID, Key: first.ReleaseKey}}
			q.Episode = 2
			release.Title = "Show S01 COMPLETE 1080p WEB"
			if protocol == "torrent" {
				release.Title += " NEW"
			} else {
				release.NZBURL = "https://other.invalid/new"
			}
			for _, q.RequestID = range []string{"preview", "new-leader"} {
				if _, why := matchMovie(q, savedConnection{}, release); why != "previously_skipped" {
					t.Fatal("relisted pack eligible", why)
				}
			}
			if protocol == "torrent" {
				release.Magnet = "magnet:?xt=urn:btih:" + strings.Repeat("c", 40)
			} else {
				release.Title += " REPACK"
			}
			second, reason := matchMovie(q, savedConnection{}, release)
			if reason != "" || second.ReleaseKey == first.ReleaseKey {
				t.Fatal("valid replacement rejected", reason)
			}
			q.SkippedPacks = append(q.SkippedPacks, contract.PackExclusion{Scope: q.RequestID, Key: second.ReleaseKey})
			q.RequestID = "third"
			if _, why := matchMovie(q, savedConnection{}, release); why != "previously_skipped" {
				t.Fatal("second pack eligible", why)
			}
		})
	}
}

func TestMovieRuleBoundariesAndBindings(t *testing.T) {
	var unexpected atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/source" {
			unexpected.Add(1)
			return
		}
		fmt.Fprint(w, `<rss><channel>`)
		item := func(name string, size int64, seeds int, id string) {
			fmt.Fprintf(w, `<item><title>Film.2026.1080p.%s</title><link>magnet:?xt=urn:btih:%s</link><size>%d</size><attr name="seeders" value="%d"/>%s</item>`, name, strings.Repeat("e", 40), size, seeds, id)
		}
		match := `<attr name="tmdbid" value="1"/>`
		item("Missing", 1<<30, 10, "")
		item("Bad", 1<<30, 99, `<attr name="tmdbid" value="oops"/>`)
		item("Wrong", 1<<30, 90, `<attr name="tmdbid" value="2"/>`)
		item("Duplicate", 1<<30, 80, match+`<attr name="tmdbid" value="2"/>`)
		item("Small", 500<<20-1, 70, match)
		item("Large", 20<<30+1, 60, match)
		item("Unseeded", 1<<30, 4, match)
		item("Best", 500<<20, 5, match)
		item("Second", 20<<30, 5, match)
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	source, _ := ident.NewV7()
	client, _ := ident.NewV7()
	src := contract.AcquisitionConnectionConfig{Name: "A", URL: server.URL + "/source", Kind: "torznab", Enabled: true}
	put := func(id string, c contract.AcquisitionConnectionConfig) {
		t.Helper()
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	put(source, src)
	other, _ := ident.NewV7()
	put(other, contract.AcquisitionConnectionConfig{Name: "B", URL: server.URL + "/other", Kind: "torznab", Enabled: true})
	put(client, contract.AcquisitionConnectionConfig{Name: "Client", URL: server.URL, Kind: "deluge", Secret: "test", Enabled: true})
	endpoints := s.movieEndpoints()
	rule := &contract.MovieRule{SourceBinding: endpoints.Sources[0].Binding, ClientBinding: endpoints.Clients[0].Binding, QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 5, MinMiB: 500, MaxGiB: 20, RequireTMDB: true}}
	q := contract.MovieSearch{RequestID: "1", TMDBID: 1, Title: "Film", Year: "2026", Quality: rule.Quality, Rule: rule}
	s, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	opts, _, _ := s.movieOptions(t.Context(), q)
	if opts.Sources != 1 || len(opts.Clients) != 1 || len(opts.Items) != 2 || opts.Items[0].Title != "Film.2026.1080p.Best" {
		t.Fatalf("wrong strict matches %#v", opts)
	}
	if opts.Items[0].ReleaseKey == "" || opts.Items[0].ReleaseKey != opts.Items[1].ReleaseKey || opts.Items[0].ID == opts.Items[1].ID {
		t.Fatal("relisting an identical torrent bypassed the exclusion identity")
	}
	reasons := map[string]int{"identity": 3, "missing_id": 1, "size": 2, "seeders": 1}
	for _, v := range opts.Skipped {
		if reasons[v.Reason] != v.Count {
			t.Fatal("wrong count", opts.Skipped)
		}
		delete(reasons, v.Reason)
	}
	if len(reasons) != 0 {
		t.Fatal("missing rejection counts", reasons)
	}
	rule.RequireTMDB = false
	opts, _, _ = s.movieOptions(t.Context(), q)
	if len(opts.Items) != 3 || opts.Items[0].Title != "Film.2026.1080p.Missing" {
		t.Fatal("only missing IDs should use title fallback")
	}
	selectBest := contract.MovieDispatch{Search: q, Selection: contract.MovieSelection{Quality: rule.Quality, ReleaseID: opts.Items[0].ID, ClientID: client, ClientRevision: 1}}
	rule.MinSeeders = 11
	if got := s.dispatch(t.Context(), selectBest); got.Status != "blocked" {
		t.Fatal("failed recheck")
	}
	if err := s.Delete(source, 1); err != nil {
		t.Fatal(err)
	}
	put(source, src)
	if opts, _, _ := s.movieOptions(t.Context(), q); opts.Sources != 0 {
		t.Fatal("reused connection ID inherited trust")
	}
	if unexpected.Load() != 0 {
		t.Fatal("contacted unrelated source or client")
	}
}

func TestQualityRankingAndFinalSelection(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, "<rss><channel>")
		for i, title := range []string{"720p.AV1", "1080p.HEVC", "2160p.x265", "2160p.720p", "2160p.H.264", "1080p.h265.AVC", "2160p"} {
			fmt.Fprintf(w, `<item><title>Film.2026.%s</title><link>magnet:?xt=urn:btih:%040x</link><size>2000000000</size><attr name="seeders" value="%d"/></item>`, title, i+1, 50-i)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer server.Close()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Source", Kind: "torznab", URL: server.URL, Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	rule := &contract.MovieRule{SourceBinding: s.movieEndpoints().Sources[0].Binding, QualityLimits: contract.QualityLimits{Quality: "2160p", Fallback: "1080p", LastChoice: "720p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8}}
	q := contract.MovieSearch{TMDBID: 1, RequestID: "test", Title: "Film", Year: "2026", Quality: "2160p", Rule: rule}
	for _, tc := range []struct {
		codec string
		count int
		title string
	}{
		{"", 6, "2160p.x265"}, {"h265", 2, "2160p.x265"}, {"av1", 1, "720p.AV1"}, {"h264", 1, "2160p.H.264"},
	} {
		rule.Codec = tc.codec
		opts, _, _ := s.movieOptions(t.Context(), q)
		if len(opts.Items) != tc.count || opts.Items[0].Title != "Film.2026."+tc.title {
			t.Fatal(tc, opts)
		}
	}
	if calls.Load() != 4 {
		t.Fatal("should query once per preview regardless of fallback count")
	}
	rule.Codec = "h265"
	rule.MinSeeders = 49
	opts, _, _ := s.movieOptions(t.Context(), q)
	if len(opts.Items) != 1 || opts.Items[0].Quality != "1080p" {
		t.Fatal("wrong fallback", opts)
	}
	q.Rule = nil
	opts, _, _ = s.movieOptions(t.Context(), q)
	if len(opts.Items) != 3 {
		t.Fatal("manual quality search widened", opts)
	}
}

func TestFormatRanking(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		fmt.Fprintf(w, `<rss><channel><response total="5" offset="%s"/>`, offset)
		for i, title := range []string{"1080p.WEB-DL", "1080p.BluRay.TrueHD.Atmos.ATMOS", "720p.BluRay.REMUX.Atmos", "1080p.WEB.DV", "720p.WEBRip.Dolby.Vision.HDR10.PROPER2"} {
			// A high-scoring fallback appears first, then two pages of preferred releases.
			if offset != []string{"1", "2", "0", "2", "2"}[i] {
				continue
			}
			fmt.Fprintf(w, `<item><title>Atmos.2026.%s</title><link>magnet:?xt=urn:btih:%040x</link><size>2000000000</size><attr name="seeders" value="%d"/></item>`, title, i+1, 99-i*20)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer server.Close()
	s, _ := Open(filepath.Join(t.TempDir(), "state.json"))
	id, _ := ident.NewV7()
	if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Source", Kind: "torznab", URL: server.URL, Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	rule := &contract.MovieRule{SourceBinding: s.movieEndpoints().Sources[0].Binding, QualityLimits: contract.QualityLimits{Quality: "1080p", Fallback: "720p", MinSeeders: 1, MinMiB: 10, MaxGiB: 8, ScoreWeb: 10, ScoreAtmos: 20, ScoreDv: -50, ScoreRemux: 100, ScoreLossless: 5, ScoreHdr: 30, ScoreRepack: 15}}
	q := contract.MovieSearch{TMDBID: 1, RequestID: "test", Title: "Atmos", Year: "2026", Quality: "1080p", Rule: rule}
	opts, _, _ := s.movieOptions(t.Context(), q)
	if len(opts.Items) != 4 || len(opts.Skipped) != 1 || opts.Skipped[0].Reason != "score" {
		t.Fatal(opts)
	}
	for i, want := range []int{25, 10, 120, 5} {
		if opts.Items[i].Score != want {
			t.Fatal(opts.Items)
		}
	}
	rule.QualityTiers = []string{"WEBDL-1080p,WEBRip-720p", "Bluray-1080p"}
	opts, _, _ = s.movieOptions(t.Context(), q)
	// The two WEB releases tie on quality, so their scores decide. The
	// higher-scoring BluRay ranks behind both. Bare WEB is ambiguous.
	if len(opts.Items) != 3 || opts.Items[0].Score != 10 || opts.Items[1].Score != 5 || opts.Items[2].Score != 25 || opts.Items[2].QualityTier != 2 || len(opts.Skipped) != 1 || opts.Skipped[0].Reason != "quality_source" || opts.Skipped[0].Count != 2 {
		t.Fatal(opts)
	}
	rule.QualityTiers = nil
	rule.ScoreMinimum = 26
	opts, _, _ = s.movieOptions(t.Context(), q)
	if len(opts.Items) != 1 || opts.Items[0].Score != 120 || opts.Items[0].Quality != "720p" {
		t.Fatal(opts)
	}
	rule.ScoreWeb = contract.MaxWeight + 1
	if rule.Valid() {
		t.Fatal("unbounded weight")
	}
}

func TestOrderedIndexerSearch(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	var empty, offline atomic.Bool
	var unexpected atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/primary" && offline.Load() {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "<rss><channel>")
		write := func(name, key string, seeds int, age time.Duration) {
			fmt.Fprintf(w, `<item><title>%s</title><link>magnet:?xt=urn:btih:%s</link><size>1073741824</size><attr name="seeders" value="%d"/><pubDate>%s</pubDate></item>`, name, strings.Repeat(key, 40), seeds, now.Add(-age).Format(time.RFC1123Z))
		}
		switch r.URL.Path {
		case "/primary":
			if !empty.Load() {
				write("Show.S01E03.1080p.WEB", "a", 5, time.Hour)
			}
		case "/alternate":
			write("Show.S01E03.1080p.WEB", "a", 40, time.Hour)
			write("Show.S01E03.1080p.WEB.PROPER", "b", 50, time.Hour)
			write("Show.S01E03.1080p.BLURAY", "c", 90, 10*time.Minute)
		default:
			unexpected.Add(1)
		}
		fmt.Fprint(w, "</channel></rss>")
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "connections.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"primary", "alternate", "ignored", "client"} {
		c := contract.AcquisitionConnectionConfig{Name: name, Kind: "torznab", URL: srv.URL + "/" + name, Enabled: true}
		if name == "client" {
			c.Kind = "deluge"
			c.Secret = "fixture"
		}
		id, _ := ident.NewV7()
		if _, err := s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: c}); err != nil {
			t.Fatal(err)
		}
	}
	endpoints := s.movieEndpoints()
	bind := map[string]string{}
	for _, src := range endpoints.Sources {
		bind[src.Name] = src.Binding
	}
	rule := &contract.MovieRule{SourceBinding: bind["primary"], ClientBinding: endpoints.Clients[0].Binding, AdditionalSources: []contract.SourcePreference{{Binding: bind["alternate"], DelayMinutes: 30}}, QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 1, MaxGiB: 10, ScoreBluray: 100}}
	q := contract.MovieSearch{RequestID: "episode", TMDBID: 5, Title: "Show", Year: "2026", Season: 1, Episode: 3, Quality: rule.Quality, Rule: rule}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	search := func() contract.MovieOptions { opts, _, _ := s.movieOptions(t.Context(), q); return opts }
	first := search()
	if first.Sources != 2 || first.Unavailable != 0 || len(first.Items) != 2 || first.Items[0].Source != "primary" || first.Items[1].Source != "alternate" || first.RetryAt != now.Add(20*time.Minute).Format(time.RFC3339) {
		t.Fatal(first)
	}
	q.SkipKeys = []string{first.Items[0].ReleaseKey}
	if next := search(); len(next.Items) != 1 || next.Items[0].ID != first.Items[1].ID {
		t.Fatal("skipped mirror eligible", next)
	}
	q.SkipKeys = nil
	empty.Store(true)
	if next := search(); len(next.Items) != 2 || next.Items[0].Source != "alternate" {
		t.Fatal(next)
	}
	offline.Store(true)
	if next := search(); next.Unavailable != 1 || len(next.Items) != 2 {
		t.Fatal(next)
	}
	offline.Store(false)
	empty.Store(false)
	rule.AdditionalSources[0].DelayMinutes = 0
	rule.TorrentDelay = 20
	if next := search(); next.RetryAt != now.Add(10*time.Minute).Format(time.RFC3339) {
		t.Fatal("protocol delay lost", next)
	}
	rule.TorrentDelay = 0
	if next := search(); len(next.Items) != 3 || next.Items[0].Score != 100 || next.Items[0].Source != "alternate" {
		t.Fatal("score priority", next)
	}
	rule.AdditionalSources[0].Binding = rule.SourceBinding
	if next := search(); next.Sources != 0 || unexpected.Load() != 0 {
		t.Fatal("unapproved source", next)
	}
}
