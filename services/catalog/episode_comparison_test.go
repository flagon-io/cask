package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestEpisodeComparison(t *testing.T) {
	for _, tc := range []struct {
		name        string
		code, reads int
	}{
		{"verified", 200, 2}, {"unmatched", 200, 2}, {"ambiguous", 200, 2}, {"unavailable", 200, 2},
		{"no auth", 401, 0}, {"member", 403, 0}, {"other library", 409, 0}, {"changed series", 409, 1},
		{"short list", 409, 2}, {"duplicate", 409, 0}, {"conflict", 409, 0}, {"foreign episode", 503, 2}, {"redirect", 503, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads.Add(1)
				if r.Method != "GET" || r.Header.Get("X-Api-Key") != "private" {
					t.Error("invalid upstream request")
				}
				switch r.URL.RequestURI() {
				case "/prefix/api/v3/series/5":
					if tc.name == "redirect" {
						http.Redirect(w, r, "/private", 302)
						return
					}
					tvdb, count := 42, 2
					if tc.name == "changed series" {
						tvdb++
					}
					if tc.name == "short list" {
						count++
					}
					json.NewEncoder(w).Encode(map[string]any{"id": 5, "monitored": true, "tvdbId": tvdb, "tmdbId": 9, "statistics": map[string]int{"totalEpisodeCount": count}})
				case "/prefix/api/v3/episode?seriesId=5":
					series := 5
					if tc.name == "foreign episode" {
						series++
					}
					json.NewEncoder(w).Encode([]map[string]any{
						{"id": 1, "seriesId": series, "seasonNumber": 2, "episodeNumber": 10, "monitored": true, "hasFile": false, "airDateUtc": "2024-05-01T17:00:00-06:00", "overview": "private"},
						{"id": 2, "seriesId": series, "seasonNumber": 0, "episodeNumber": 1, "monitored": false, "hasFile": true},
					})
				default:
					t.Error("unexpected upstream path")
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			show := contract.Item{Kind: "series", ID: "s:5", SourceID: "s", ExternalID: 5, TVDBID: 42, TMDBID: 9}
			local := contract.Item{Kind: "series", ID: "l:3", SourceID: "l", TMDBID: 9, IndexedEpisodes: map[[2]int]bool{{2, 10}: true, {2, 11}: true}}
			if tc.name == "ambiguous" {
				local.AmbiguousEpisodes = true
			}
			if tc.name == "conflict" {
				local.TVDBID = 43
			}
			data := snapshot{at: time.Now(), items: []contract.Item{show, local}, sources: []contract.Source{{ID: "s", Kind: "sonarr", Status: "connected"}, {ID: "l", Kind: "local", Status: "connected"}}}
			if tc.name == "duplicate" {
				data.items = append(data.items, local)
			}
			if tc.name == "unavailable" {
				data.sources[1].Status = "unavailable"
			}
			data.comparison = func() []comparisonSet { return compareSources(data) }
			s := &Service{cache: data, client: newSourceClient(), managersReadOnly: true, config: Config{Sources: []SourceConfig{{ID: "s", Kind: "sonarr", URL: srv.URL + "/prefix", APIKey: "private"}}}}
			library := "l"
			if tc.name == "unmatched" {
				library = ""
			}
			if tc.name == "other library" {
				library = "other"
			}
			req := httptest.NewRequest("GET", "/v1/comparison/episodes?series_id=s:5&tvdb_id=42&library="+library, nil)
			if tc.name != "no auth" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
			req.Header.Set("X-Cask-Viewer", "fixture")
			if tc.name != "member" {
				req.Header.Set("X-Cask-Admin", "true")
			}
			w := httptest.NewRecorder()
			s.Handler(token).ServeHTTP(w, req)
			if w.Code != tc.code || int(reads.Load()) != tc.reads || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("status %d, reads %d", w.Code, reads.Load())
			}
			if w.Code != 200 {
				return
			}
			var out contract.EpisodeComparison
			if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.LibraryStatus != tc.name || w.Header().Get("Cache-Control") != "no-store" || !out.SeriesMonitored {
				t.Fatal("bad comparison")
			}
			rows := out.Episodes
			if len(rows) < 2 || rows[0].Season != 0 || !rows[0].SonarrFile || *rows[0].Monitored || !*rows[1].Monitored || rows[1].AirDateUTC != "2024-05-01T23:00:00Z" {
				t.Fatal(rows)
			}
			if tc.name == "verified" {
				if len(rows) != 3 || *rows[0].LibraryFile || !*rows[1].LibraryFile || rows[2].Monitored != nil || !*rows[2].LibraryFile {
					t.Fatal(rows)
				}
			} else if len(rows) != 2 || rows[0].LibraryFile != nil || rows[1].LibraryFile != nil {
				t.Fatal("missing evidence reported as absence")
			}
		})
	}
}

func TestEpisodeRowsIncomplete(t *testing.T) {
	var row sonarrEpisode
	if json.Unmarshal([]byte(`{"id":1,"seriesId":2,"seasonNumber":1,"episodeNumber":1,"monitored":false,"hasFile":false}`), &row) != nil {
		t.Fatal("fixture")
	}
	duplicate := row
	duplicate.ID++
	missing := row
	missing.HasFile = nil
	for _, set := range [][]sonarrEpisode{nil, {row, duplicate}, {missing}, make([]sonarrEpisode, maxComparedEpisodes+1)} {
		if _, ok := episodeRows(set, 2, nil); ok {
			t.Fatal("accepted incomplete or duplicate data")
		}
	}
}
