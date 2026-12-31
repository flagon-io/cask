package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestReviewedScoreUpgrades(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sample acquisition.FormatSample
		if r.URL.Path != "/v1/movie/score-baseline" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer internal" || json.NewDecoder(r.Body).Decode(&sample) != nil || sample.Limits.Quality != "2160p" || sample.Limits.Fallback != "" || sample.Limits.ScoreHdr != 40 || len(sample.AudioLanguages) != 2 || sample.AudioLanguages[0] != "en" || sample.AudioLanguages[1] != "pt-br" || sample.OriginalLanguage != "ja" || sample.SizeBytes != 123456789 || sample.Suffix != "2160p.WEB-DL" {
			t.Error("incorrect score request")
		}
		json.NewEncoder(w).Encode(acquisition.FormatResult{Resolution: "2160p", Source: "WEBDL", Score: 10, Rejection: "score"})
	}))
	defer server.Close()
	s, err := Open("", server.URL)
	if err != nil || s.ConnectCatalog(server.URL, "internal") != nil || s.ConnectAcquisition(server.URL) != nil {
		t.Fatal("setup", err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Formats = []acquisition.FormatRule{{Name: "Original", Mode: "score", Points: -5, Conditions: []acquisition.FormatCondition{{Kind: "language", Value: "original"}}}}
	rule.Fallback = "720p"
	rule.ScoreWeb, rule.ScoreHdr, rule.ScoreMinimum, rule.UpgradeDelta = 10, 40, 12, 10
	file := contract.FileVersion{OriginalLanguage: "ja", Bytes: 123456789, Quality: "2160p", Verified: true, SourceLabel: "WEBDL"}
	file.Tracks = []contract.EmbeddedTrack{
		{Kind: "audio", Language: "eng", Codec: "aac", Channels: 2},
		{Kind: "audio", Language: "en-US", Codec: "aac", Channels: 2},
		{Kind: "audio", Language: "por-BR", Codec: "aac", Channels: 2},
		{Kind: "audio", Language: "jpn", Codec: "aac", Channels: 2, Commentary: true},
		{Kind: "audio", Language: "jpn", Codec: "unknown", Channels: 2},
		{Kind: "audio", Language: "fr", Codec: "aac"},
		{Kind: "subtitle", Language: "ja", Codec: "srt", Channels: 2},
	}
	baseline := &contract.ScoreBaseline{Suffix: "2160p.WEB-DL", Score: 10}
	active := installedRelease{Quality: file.Quality, File: processing.Receipt{Inode: 42}}
	check := func(want bool, target string, b *contract.ScoreBaseline) {
		t.Helper()
		err := s.reviewScore(t.Context(), "", rule, target, b, &file, &active)
		if (err == nil) != want || active.ReviewedScore != want {
			t.Fatal(target, err, active)
		}
	}
	check(false, "score", nil)
	check(false, "2160p", baseline)
	baseline.Score = 9
	check(false, "score", baseline)
	baseline.Score = 10
	file.SourceLabel = "HDTV"
	check(false, "score", baseline)
	file.SourceLabel = "WEBDL"
	check(true, "score", baseline)
	j := fulfillmentJob{Independent: true, Rule: rule}
	updateJob(&j, "available", "")
	for _, target := range []int{0, 10, 19, 51} {
		if s.state.adoptVersion("film", &j, active, "score", target) == nil {
			t.Fatalf("accepted invalid target %d", target)
		}
	}
	if err := s.state.adoptVersion("film", &j, active, "score", 50); err != nil {
		t.Fatal(err)
	}
	if j.Rule.Quality != "2160p" || j.Rule.Fallback != "" || rule.Fallback != "720p" || !j.protectedOriginal(*j.Installed) {
		t.Fatal("lost baseline or modified shared rule")
	}
	data, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	var restored fulfillmentJob
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.improves("1080p", 50) || restored.improves("2160p", 19) || !restored.improves("2160p", 20) {
		t.Fatal("resolution or gain changed after restart")
	}
	restored.Installed.ReviewedScore = false
	if restored.improves("2160p", 50) {
		t.Fatal("legacy original replaced for points")
	}
	restored.Selection = &acquisition.MovieSelection{Quality: "2160p"}
	restored.SelectedScore = 50
	if status, _ := restored.recordImport(processing.Receipt{Inode: 43}); status != "imported" || restored.improves("2160p", 60) {
		t.Fatal("did not stop at score target")
	}
}
