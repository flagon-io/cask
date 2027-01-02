package discovery

import (
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"testing"
)

func TestSDProfileRespectsRequestQuality(t *testing.T) {
	for _, sd := range []string{"480p", "576p"} {
		rule := &acquisition.MovieRule{QualityLimits: acquisition.QualityLimits{Quality: sd}}
		if !validQuality(sd) || requestRule(rule, "") != rule || requestRule(rule, "standard") != nil || requestRule(rule, "4k") != nil {
			t.Fatal("SD changed request class", sd)
		}
		rule.Fallback = "720p"
		rule.QualityTiers = []string{"WEBDL-" + sd, "HDTV-720p"}
		filtered := requestRule(rule, "standard")
		if filtered == nil || filtered.Quality != "720p" || filtered.Fallback != "" || len(filtered.QualityTiers) != 1 || rule.Quality != sd {
			t.Fatal("filtered rule", filtered)
		}
		for _, target := range []string{"480p", "576p", "720p", "1080p", "2160p", "unknown"} {
			want := target == "720p" || target == "1080p" || target == "2160p"
			if higherResolution(sd, target) != want || higherResolution("720p", sd) {
				t.Error(sd, target)
			}
		}
	}
}
