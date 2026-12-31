package catalog

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestLanguageProfileImports(t *testing.T) {
	for _, tc := range []struct {
		manager string
		id      int
		want    string
	}{
		{"radarr", 26, "hi"}, {"sonarr", 26, "ar"},
		{"radarr", 30, "pt-br"}, {"sonarr", 30, "uk"},
		{"radarr", 37, "es-419"}, {"sonarr", 37, "fa"},
		{"radarr", 60, "pa"}, {"sonarr", 53, "ga"},
		{"sonarr", -2, "original"}, {"radarr", 0, "und"},
	} {
		var f managerFormat
		raw := fmt.Sprintf(`{"specifications":[{"implementation":"LanguageSpecification","required":true,"negate":true,"fields":[{"name":"exceptLanguage","value":true},{"name":"value","value":%d}]}]}`, tc.id)
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		p, c, issue := f.releaseRule(tc.manager, "")
		if p != "" || len(c) != 1 || issue != "" || c[0].Kind != "language" || c[0].Value != tc.want || !c[0].Required || !c[0].Negate || !c[0].ExceptLanguage {
			t.Fatalf("mapping %+v: %q %+v %q", tc, p, c, issue)
		}
	}

	for _, fields := range []string{
		`{"name":"value","value":null}`, `{"name":"value","value":-1}`, `{"name":"value","value":"1"}`,
		`{"name":"value","value":1},{"name":"value","value":2}`,
		`{"name":"value","value":1},{"name":"exceptLanguage","value":"false"}`,
		`{"name":"value","value":1},{"name":"exceptLanguage","value":null}`,
		`{"name":"value","value":1},{"name":"unexpected","value":true}`,
		`{"name":"exceptLanguage","value":true}`,
	} {
		var f managerFormat
		raw := `{"specifications":[{"implementation":"ReleaseTitleSpecification","fields":[{"name":"value","value":"web"}]},{"implementation":"LanguageSpecification","fields":[` + fields + `]}]}`
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			t.Fatal(err)
		}
		if p, c, issue := f.releaseRule("sonarr", ""); p != "" || c != nil || issue != "unsupported" {
			t.Fatal("partial rule", fields, p, c, issue)
		}
	}
}
