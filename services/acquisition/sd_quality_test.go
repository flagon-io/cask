package acquisition

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSDQualitySelection(t *testing.T) {
	limits := contract.QualityLimits{Quality: "720p", Fallback: "576p", LastChoice: "480p", MinMiB: 1, MaxGiB: 8, MinSeeders: 1, QualityTiers: []string{"HDTV-720p", "WEBDL-576p", "WEBRip-480p"}}
	if !limits.Valid() {
		t.Fatal("valid source order rejected")
	}
	size, seeds := int64(1<<30), 6
	r := adapter.Release{Protocol: "torrent", SizeBytes: &size, Seeders: &seeds, Magnet: "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)}
	q := contract.MovieSearch{Title: "Example", TMDBID: 42, Year: "2026", Quality: "720p", Rule: &contract.MovieRule{QualityLimits: limits}}
	for suffix, want := range map[string]string{
		"720p.HDTV": "720p", "576p.WEB-DL": "576p", "480p.WEBRip": "480p",
		"576p.WEBRip": "", "480p.WEB-DL": "", "576i.WEB-DL": "", "480p.576p.WEBRip": "",
		"480p.WEBRip.DVDSCR": "", "SD.WEBRip": "", "576p.HDTS.WEB-DL": "",
	} {
		r.Title = "Example.2026." + suffix
		hit, reason := matchMovie(q, savedConnection{}, r)
		if hit.Quality != want || (reason == "") != (want != "") {
			t.Errorf("%q: got %q (%s)", suffix, hit.Quality, reason)
		}
		result, err := testFormat(contract.FormatSample{Limits: limits, Suffix: suffix})
		if err != nil || (result.Rejection == "") != (want != "") {
			t.Errorf("%q preview: %v %v", suffix, result, err)
		}
	}
	q.Rule = nil
	r.Title = "Example.2026.480p.WEBRip"
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "resolution" {
		t.Fatal("implicit SD fallback", reason)
	}
	q.Quality = "480p"
	if _, reason := matchMovie(q, savedConnection{}, r); reason != "" {
		t.Fatal("explicit SD", reason)
	}
	limits.QualityTiers = append(limits.QualityTiers, "HDTV-1080p")
	if limits.Valid() {
		t.Fatal("four resolutions would truncate the profile")
	}
}
