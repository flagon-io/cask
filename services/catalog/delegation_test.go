package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestDelegateExactIdentityAndNoBlindWrites(t *testing.T) {
	var mu sync.Mutex
	var writes int
	movies := []arrRecord{}
	series := []arrRecord{}
	var unavailable, wrongLookup, ambiguous bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-Api-Key") != "fixture-secret" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/other/") {
			if unavailable {
				w.WriteHeader(503)
				return
			}
			_ = json.NewEncoder(w).Encode([]arrRecord{})
			return
		}
		kind := "movie"
		if strings.HasPrefix(r.URL.Path, "/sonarr/") {
			kind = "series"
		}
		if strings.HasSuffix(r.URL.Path, "/qualityprofile") {
			_, _ = w.Write([]byte(`[{"id":1,"name":"HD"}]`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/rootfolder") {
			_, _ = w.Write([]byte(`[{"id":2,"path":"/media"},{"id":3,"path":"/unavailable","accessible":false}]`))
			return
		}
		if strings.Contains(r.URL.Path, "/lookup") {
			if kind == "movie" {
				id, _ := strconv.Atoi(r.URL.Query().Get("tmdbId"))
				if wrongLookup {
					id++
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 444, "tmdbId": id, "title": "Fixture Movie", "titleSlug": "fixture-movie", "path": "/do-not-use", "tags": []int{9}, "addOptions": map[string]bool{"searchForMovie": true}})
				return
			}
			if r.URL.Query().Get("term") != "tvdb:200" {
				t.Error("non-exact lookup")
			}
			_, _ = w.Write([]byte(`[{"id":99,"tvdbId":200,"title":"Fixture Series","titleSlug":"fixture-series","seriesType":"standard","seasons":[{"seasonNumber":0},{"seasonNumber":1}]}]`))
			return
		}
		if r.Method == "GET" {
			if kind == "movie" {
				_ = json.NewEncoder(w).Encode(movies)
			} else {
				_ = json.NewEncoder(w).Encode(series)
			}
			return
		}
		if r.Method != "POST" {
			t.Errorf("unexpected mutation %s", r.Method)
			w.WriteHeader(405)
			return
		}
		writes++
		var p map[string]any
		if json.NewDecoder(r.Body).Decode(&p) != nil {
			t.Error("bad payload")
			w.WriteHeader(400)
			return
		}
		for _, k := range []string{"id", "path", "tags"} {
			if _, ok := p[k]; ok {
				t.Errorf("unsafe field %s", k)
			}
		}
		if p["qualityProfileId"] != float64(1) || p["rootFolderPath"] != "/media" || p["monitored"] != true {
			t.Errorf("invalid payload %v", p)
		}
		if kind == "movie" {
			if p["addOptions"].(map[string]any)["searchForMovie"] != false {
				t.Error("search not explicitly enabled")
			}
			created := arrRecord{ID: writes, TMDBID: int(p["tmdbId"].(float64)), Title: "Fixture Movie"}
			movies = append(movies, created)
			if ambiguous {
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(created)
		} else {
			if p["tvdbId"] != float64(200) || p["seasons"].([]any)[0].(map[string]any)["monitored"] != false || p["addOptions"].(map[string]any)["searchForMissingEpisodes"] != true {
				t.Errorf("invalid series payload %v", p)
			}
			created := arrRecord{ID: writes, TVDBID: 200, Title: "Fixture Series"}
			series = append(series, created)
			w.WriteHeader(201)
			_ = json.NewEncoder(w).Encode(created)
		}
	}))
	defer up.Close()
	src := SourceConfig{ID: "movies", Name: "Movies", Kind: "radarr", URL: up.URL + "/radarr", APIKey: "fixture-secret"}
	tv := SourceConfig{ID: "shows", Name: "Shows", Kind: "sonarr", URL: up.URL + "/sonarr", APIKey: "fixture-secret"}
	other := SourceConfig{ID: "other", Name: "Other", Kind: "radarr", URL: up.URL + "/other", APIKey: "fixture-secret"}
	s, err := New(Config{Sources: []SourceConfig{src, tv, other}})
	if err != nil {
		t.Fatal(err)
	}
	target := func(src SourceConfig) contract.DelegationTarget {
		return contract.DelegationTarget{SourceID: src.ID, Binding: sourceBinding(src), QualityProfileID: 1, RootFolderID: 2, RootFolderPath: "/media"}
	}
	in := contract.DelegationInput{Target: target(src), Kind: "movie", TMDBID: 100}
	want := func(status string, count int) {
		t.Helper()
		out := s.delegate(context.Background(), in)
		mu.Lock()
		defer mu.Unlock()
		if out.Status != status || writes != count {
			t.Fatalf("got %+v, writes %d; want %s/%d", out, writes, status, count)
		}
	}
	opts, err := s.options(context.Background(), src)
	if err != nil || len(opts.RootFolders) != 1 || opts.Binding != in.Target.Binding {
		t.Fatal(opts, err)
	}
	mu.Lock()
	unavailable = true
	mu.Unlock()
	want("retryable", 0)
	mu.Lock()
	unavailable = false
	wrongLookup = true
	mu.Unlock()
	want("blocked", 0)
	mu.Lock()
	wrongLookup = false
	mu.Unlock()
	in.Target.RootFolderPath = "/wrong"
	want("blocked", 0)
	in.Target = target(src)
	in.Target.Binding = strings.Repeat("0", 64)
	want("blocked", 0)
	in.Target = target(src)
	in.ReconcileOnly = true
	want("not_found", 0)
	in.ReconcileOnly = false
	want("delegated", 1)
	want("already_managed", 1)
	in.TMDBID = 101
	mu.Lock()
	ambiguous = true
	mu.Unlock()
	want("uncertain", 2)
	in.ReconcileOnly = true
	want("already_managed", 2)
	in = contract.DelegationInput{Target: target(tv), Kind: "series", TMDBID: 10}
	want("blocked", 2)
	in.TVDBID = 200
	in.Target.SearchOnAdd = true
	want("delegated", 3)
	want("already_managed", 3)
	req := httptest.NewRequest("PUT", "/v1/delegation", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	s.Handler(token).ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatal("unprotected delegation endpoint", rec.Code)
	}
}
