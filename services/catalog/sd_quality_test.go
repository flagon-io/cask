package catalog

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestSDManagerFormat(t *testing.T) {
	for _, height := range []string{"480", "576"} {
		var f managerFormat
		if err := json.Unmarshal([]byte(`{"specifications":[{"implementation":"ResolutionSpecification","fields":[{"name":"value","value":`+height+`}]}]}`), &f); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"radarr", "sonarr"} {
			pattern, conditions, issue := f.releaseRule(kind, "")
			if pattern != "" || issue != "" || len(conditions) != 1 || conditions[0].Kind != "resolution" || conditions[0].Value != height+"p" {
				t.Fatal(kind, conditions, issue)
			}
		}
	}
}

func TestSDManagerQualityOrder(t *testing.T) {
	var p managerQuality
	if err := json.Unmarshal([]byte(`{"name":"Series","items":[
        {"allowed":true,"quality":{"name":"WEBRip-720p"}},
        {"allowed":true,"quality":{"name":"WEBDL-480p"}},
        {"allowed":true,"quality":{"name":"WEBDL-576p"}},
        {"allowed":true,"quality":{"name":"HDTV-720p"}},
        {"allowed":true,"quality":{"name":"WEBDL-1080p"}}
    ]}`), &p); err != nil {
		t.Fatal(err)
	}
	order, ok := p.order("fixture")
	if !ok || order.Unsupported != 1 || !slices.Equal(order.Resolutions, []string{"1080p", "720p", "576p"}) || !slices.Equal(order.QualityTiers, []string{"WEBDL-1080p", "HDTV-720p", "WEBDL-576p", "WEBRip-720p"}) {
		t.Fatalf("unexpected profile: %+v", order)
	}
}
