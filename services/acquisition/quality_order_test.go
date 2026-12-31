package acquisition

import (
	"testing"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestQualityOrder(t *testing.T) {
	limits := contract.QualityLimits{Quality: "1080p", Fallback: "720p", MinMiB: 1, MinSeeders: 1, MaxGiB: 8, QualityTiers: []string{"Remux-1080p", "WEBDL-1080p,WEBRip-1080p", "HDTV-720p"}}
	for suffix, want := range map[string]int{
		"1080p.Blu-ray.REMUX": 1, "REMUX.1080p.BluRay": 1, "1080p.WEB": 2, "1080p.WEB-DL": 2, "1080p.WEBRip": 2, "720p.HDTV": 3,
		"720p.WEB": 0, "1080p.BluRay": 0, "1080p.WEBRip.REMUX": 0, "1080p.HDTV": 0, "1080p.x265": 0, "1080p.WEB-DL.BluRay": 0,
	} {
		_, tier, _ := (releaseLabels{suffix: words(suffix)}).checkSuffix("", &contract.MovieRule{QualityLimits: limits})
		result, err := testFormat(contract.FormatSample{Limits: limits, Suffix: suffix})
		if err != nil || tier != want || (result.Rejection == "quality_source") != (want == 0) {
			t.Errorf("%s: %d, %v %v", suffix, tier, result, err)
		}
	}
	for _, bad := range [][]string{{""}, {"HDTV-720p", "WEBDL-1080p"}, {"WEBDL-1080p"}, {"WEBDL-1080p,WEBDL-1080p", "HDTV-720p"}, {"WEBDL-1080p", "Remux-720p"}, {"WEB-1080p", "HDTV-720p"}} {
		limits.QualityTiers = bad
		if limits.Valid() {
			t.Fatal(bad)
		}
	}
}
