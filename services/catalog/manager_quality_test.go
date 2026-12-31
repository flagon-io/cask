package catalog

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestRadarrProfileLanguages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v3/qualityprofile" {
			t.Error("unexpected manager request")
		}
		var rows []string
		for _, extra := range []string{
			`,"language":{"id":1,"name":"private"}`, `,"language":{"id":-2}`, `,"language":{"id":-1}`,
			`,"language":{"id":26}`, `,"language":{"id":999}`, `,"language":null`,
			`,"language":{"id":"1"}`, `,"language":{"name":"English"}`, `,"language":{"id":0}`, "",
		} {
			rows = append(rows, `{"name":"HD","items":[{"allowed":true,"quality":{"name":"HDTV-1080p"}}]`+extra+"}")
		}
		w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	}))
	defer srv.Close()
	s := &Service{client: newSourceClient(), managersReadOnly: true}
	for _, kind := range []string{"radarr", "sonarr"} {
		items := s.managerOrders(t.Context(), SourceConfig{Kind: kind, URL: srv.URL, APIKey: "private"})
		if len(items) != 10 {
			t.Fatal("lost quality orders", kind, len(items))
		}
		for i, want := range []string{"en", "original", "any", "hi", "", "", "", "", "", ""} {
			if kind == "sonarr" {
				want = ""
			}
			unsupported := kind == "radarr" && i >= 4 && i < 9
			if items[i].ReleaseLanguage != want || items[i].LanguageUnsupported != unsupported || len(items[i].QualityTiers) != 1 {
				t.Fatal(kind, i, items[i])
			}
		}
		raw, _ := json.Marshal(items)
		if strings.Contains(string(raw), "private") {
			t.Fatal("reflected manager data")
		}
	}
}

func TestManagerQualityOrders(t *testing.T) {
	var reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "private" {
			t.Error("unexpected upstream request")
		}
		switch r.URL.Path {
		case "/series/api/v3/qualityprofile":
			w.Write([]byte(`[{"name":"HD","cutoff":1001,"private":"private","items":[
 {"allowed":true,"quality":{"name":"DVD"}},
 {"allowed":true,"quality":{"name":"HDTV-720p"}},
 {"allowed":true,"id":1001,"items":[{"quality":{"name":"WEBRip-1080p"}},{"quality":{"name":"WEBDL-1080p"}}]},
 {"allowed":false,"items":[{"quality":{"name":"Bluray-1080p"},"allowed":true}]},
 {"allowed":true,"quality":{"name":"Bluray-1080p Remux"}}]}]`))
		case "/broken/api/v3/qualityprofile":
			w.Write([]byte(`[{"name":"private","items":[{"allowed":true,"quality":{"name":"HDTV-720p"}},{"allowed":true,"quality":{"name":"HDTV-720p"}}]}]`))
		default:
			t.Error("unexpected manager")
		}
	}))
	defer srv.Close()
	s := &Service{client: newSourceClient(), managersReadOnly: true, config: Config{Sources: []SourceConfig{
		{Name: "Shows", Kind: "sonarr", URL: srv.URL + "/series", APIKey: "private"},
		{Name: "Broken", Kind: "sonarr", URL: srv.URL + "/broken", APIKey: "private"},
		{Name: "Movies", Kind: "radarr", URL: srv.URL, APIKey: "private"},
	}}}
	for _, code := range []int{401, 403, 200} {
		req := httptest.NewRequest("GET", "/v1/comparison/quality-profiles?kind=series", nil)
		if code != 401 {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("X-Cask-Viewer", "viewer")
		if code != 403 {
			req.Header.Set("X-Cask-Admin", "true")
		}
		w := httptest.NewRecorder()
		s.Handler(token).ServeHTTP(w, req)
		if w.Code != code || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code)
		}
		if code != 200 {
			if reads.Load() != 0 {
				t.Fatal("read before authorization")
			}
			continue
		}
		var out contract.ManagerQualityOrders
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || reads.Load() != 2 || out.Unavailable != 1 || len(out.Items) != 1 {
			t.Fatal(out)
		}
		got := out.Items[0]
		if got.QualityCutoff != 2 || got.Unsupported != 1 || !slices.Equal(got.Resolutions, []string{"1080p", "720p"}) || !slices.Equal(got.QualityTiers, []string{"Remux-1080p", "WEBRip-1080p,WEBDL-1080p", "HDTV-720p"}) {
			t.Fatal(got)
		}
	}
}
