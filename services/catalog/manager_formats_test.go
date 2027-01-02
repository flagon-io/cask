package catalog

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestManagerScoredFormats(t *testing.T) {
	var reads atomic.Int32
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "fixture-key" {
			t.Error("expected authenticated read")
		}
		switch r.URL.Path {
		case "/api/v3/qualityprofile":
			fmt.Fprint(w, `[{"name":"HD","minFormatScore":-10,"minUpgradeFormatScore":20,"cutoffFormatScore":45,"items":[{"allowed":true,"quality":{"name":"HDTV-1080p"}}],
   "formatItems":[{"format":7,"name":"Audio","score":45},{"format":8,"name":"Camera","score":-22},{"format":9,"name":"Ignored","score":0},{"format":10,"name":"Gone","score":1},{"format":11,"name":"Huge","score":-10001},{"format":12,"name":"Secret","score":1},{"format":13,"name":"fixture-key","score":1},{"format":14,"name":"Renamed","score":5},{"format":15,"name":"Duplicate","score":1}]},
   {"name":"Other","items":[{"allowed":true,"quality":{"name":"HDTV-720p"}}],"formatItems":[{"format":7,"name":"Audio","score":-5}]}]`)
		case "/api/v3/customformat":
			reads.Add(1)
			if offline.Load() {
				http.Error(w, "private response", 503)
				return
			}
			fmt.Fprint(w, `[{"id":7,"name":"Audio","specifications":[{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"\\batmos\\b"}]},{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"truehd"}]}]},
   {"id":8,"name":"Camera","specifications":[{"implementation":"ReleaseTitleSpecification","required":true,"fields":[{"name":"value","value":"cam"}]},{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"ignored"}]}]},
   {"id":11,"name":"Huge"},{"id":12,"name":"Secret","specifications":[{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"fixture-key"}]}]},
   {"id":14,"name":"Old"},{"id":15,"name":"Duplicate"},{"id":15,"name":"Duplicate"}]`)
		default:
			t.Error("unexpected upstream path")
		}
	}))
	defer server.Close()
	s := &Service{client: newSourceClient(), managersReadOnly: true}
	src := SourceConfig{Name: "Movies", Kind: "radarr", URL: server.URL, APIKey: "fixture-key"}
	orders := s.managerOrders(t.Context(), src)
	if reads.Load() != 1 || len(orders) != 2 || len(orders[0].Formats) != 8 || len(orders[1].Formats) != 1 || orders[1].Formats[0].Points != -5 {
		t.Fatal(orders)
	}
	o := orders[0]
	if o.MinimumScore != -10 || o.UpgradeGain != 20 || o.UpgradeScore != 45 || o.Formats[0].Points != 45 || o.Formats[1].Points != -22 || o.Formats[1].Pattern != "cam" {
		t.Fatal(o)
	}
	re := (acquisition.FormatRule{Regex: true, Labels: o.Formats[0].Pattern}).Pattern()
	if re == nil || !re.MatchString("web Atmos") || !re.MatchString("truehd") || re.MatchString("atmosphere") {
		t.Fatal("wrong optional match")
	}
	for i, want := range []string{"identity", "score", "expression", "identity", "identity", "identity"} {
		if f := o.Formats[i+2]; f.Issue != want || f.Pattern != "" {
			t.Fatal(i, f)
		}
	}
	raw, _ := json.Marshal(orders)
	if strings.Contains(string(raw), "fixture-key") {
		t.Fatal("credential reflected in review")
	}
	offline.Store(true)
	orders = s.managerOrders(t.Context(), src)
	if len(orders) != 2 || len(orders[0].QualityTiers) != 1 || orders[0].Formats[0].Issue != "unavailable" {
		t.Fatal("format outage lost quality groups")
	}
}

func TestManagerGroupOnly(t *testing.T) {
	var f managerFormat
	if err := json.Unmarshal([]byte(`{"specifications":[{"implementation":"ReleaseGroupSpecification","required":true,"negate":true,"fields":[{"name":"value","value":"^Group$"}]}]}`), &f); err != nil {
		t.Fatal(err)
	}
	for _, manager := range []string{"radarr", "sonarr"} {
		pattern, c, issue := f.releaseRule(manager, "")
		if issue != "" || pattern != "" || len(c) != 1 || c[0].Kind != "release_group" || c[0].Value != "^Group$" || !c[0].Required || !c[0].Negate {
			t.Fatal(manager, pattern, c, issue)
		}
		if pattern, c, issue := f.releaseRule(manager, "Group"); pattern != "" || c != nil || issue != "expression" {
			t.Fatal("manager credential in group pattern")
		}
	}
}

func TestUnsupportedManagerFormats(t *testing.T) {
	for _, spec := range []string{
		`{"implementation":"ReleaseGroupSpecification","fields":[{"name":"value","value":"(?=group)"}]}`,
		`{"implementation":"ReleaseGroupSpecification","fields":[{"name":"value","value":10}]}`,
		`{"implementation":"SizeSpecification","fields":[{"name":"max","value":2}]}`,
		`{"implementation":"SizeSpecification","fields":[{"name":"min","value":null},{"name":"max","value":2}]}`,
		`{"implementation":"SizeSpecification","fields":[{"name":"min","value":"0"},{"name":"max","value":2}]}`,
		`{"implementation":"SizeSpecification","fields":[{"name":"max","value":0},{"name":"max","value":2}]}`,
		`{"implementation":"SizeSpecification","fields":[{"name":"min","value":3},{"name":"max","value":2}]}`,
		`{"implementation":"LanguageSpecification","fields":[{"name":"value","value":999}]}`,
		`{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"(?=cam)"}]}`,
		`{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":".*"}]}`,
		`{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":2}]}`,
		`{"implementation":"ResolutionSpecification","fields":[{"name":"value","value":360}]}`,
		`{"implementation":"SourceSpecification","fields":[{"name":"value","value":999}]}`,
		`{"implementation":"SourceSpecification","fields":[{"name":"value","value":"7"}]}`,
	} {
		var f managerFormat
		if err := json.Unmarshal([]byte(`{"specifications":[{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"ok"}]},`+spec+`]}`), &f); err != nil {
			t.Fatal(err)
		}
		if pattern, conditions, issue := f.releaseRule("radarr", ""); pattern != "" || conditions != nil || issue == "" {
			t.Fatal("partially mapped format", spec)
		}
	}
	p := managerQuality{}
	for i := 1; i <= 66; i++ {
		p.FormatItems = append(p.FormatItems, managerScore{Format: i, Score: 1, Name: "Same"})
	}
	var o contract.ManagerQualityOrder
	p.previewFormats(&o, map[int]managerFormat{}, "sonarr", "")
	if len(o.Formats) != 64 || o.FormatsOmitted != 2 || o.Formats[0].Issue != "identity" {
		t.Fatal("preview bound")
	}
}

func TestManagerGroupedFormats(t *testing.T) {
	for _, tc := range []struct {
		manager string
		source  int
		want    string
	}{
		{"radarr", 6, "HDTV"}, {"radarr", 7, "WEBDL"}, {"radarr", 8, "WEBRip"}, {"radarr", 9, "Bluray"},
		{"sonarr", 1, "HDTV"}, {"sonarr", 3, "WEBDL"}, {"sonarr", 4, "WEBRip"}, {"sonarr", 6, "Bluray"},
	} {
		var f managerFormat
		raw := fmt.Sprintf(`{"specifications":[
			{"implementation":"ReleaseTitleSpecification","required":true,"fields":[{"name":"value","value":"atmos"}]},
			{"implementation":"ReleaseTitleSpecification","required":true,"negate":true,"fields":[{"name":"value","value":"dubbed"}]},
			{"implementation":"ResolutionSpecification","fields":[{"name":"value","value":1080}]},
			{"implementation":"SourceSpecification","fields":[{"name":"value","value":%d}]},
			{"implementation":"SizeSpecification","required":true,"negate":true,"fields":[{"name":"max","value":2.25},{"name":"min","value":0.5}]}]}`, tc.source)
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		p, c, issue := f.releaseRule(tc.manager, "")
		if p != "" || issue != "" || len(c) != 5 || !c[0].Required || !c[1].Required || !c[1].Negate || c[2].Kind != "resolution" || c[2].Value != "1080p" || c[3].Kind != "source" || c[3].Value != tc.want {
			t.Fatal(tc, c, issue)
		}
		if c[4].Kind != "size" || !c[4].Required || !c[4].Negate || c[4].Size == nil || c[4].Size.MinGiB != 0.5 || c[4].Size.MaxGiB != 2.25 {
			t.Fatal(tc, c[4])
		}
		if p, c, issue = f.releaseRule(tc.manager, "dubbed"); p != "" || c != nil || issue == "" {
			t.Fatal("private value in grouped rule")
		}
		for len(f.Specifications) < 17 {
			f.Specifications = append(f.Specifications, f.Specifications[0])
		}
		if p, c, issue = f.releaseRule(tc.manager, ""); p != "" || c != nil || issue == "" {
			t.Fatal("truncated rule")
		}
	}
}
