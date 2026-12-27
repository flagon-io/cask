package catalog

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

type subtitleTransport func(*http.Request) (*http.Response, error)

func (f subtitleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSubtitleSearchAvailability(t *testing.T) {
	v := &localVideo{providerID: "movie-1"}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	t.Setenv("CASK_OPENSUBTITLES_API_KEY", "test")
	if canSearchSubtitles(r, v) {
		t.Fatal("member saw admin subtitle search")
	}
	r.Header.Set("X-Cask-Admin", "true")
	if !canSearchSubtitles(r, v) {
		t.Fatal("linked movie missing search")
	}
	v.providerID = "series-2"
	v.track.Episode = 2
	if !canSearchSubtitles(r, v) {
		t.Fatal("single episode missing search")
	}
	v.track.EpisodeEnd = 3
	if canSearchSubtitles(r, v) {
		t.Fatal("ambiguous combined episode offered search")
	}
	v.providerID = "movie-1"
	t.Setenv("CASK_OPENSUBTITLES_API_KEY", "")
	if canSearchSubtitles(r, v) {
		t.Fatal("unconfigured provider offered search")
	}
}

func TestSubtitleSearch(t *testing.T) {
	v := &localVideo{providerID: "series-42", path: "private", track: contract.PlaybackTrack{Season: 2, Episode: 7}}
	calls := 0
	transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.opensubtitles.com" || r.URL.Path != "/api/v1/subtitles" || r.Header.Get("Api-Key") != "test-key" || strings.Contains(r.URL.String(), "private") {
			t.Fatal("unexpected provider request")
		}
		q := r.URL.Query()
		if q.Get("languages") != "en" || q.Get("parent_tmdb_id") != "42" || q.Get("season_number") != "2" || q.Get("episode_number") != "7" || q.Get("hearing_impaired") != "only" {
			t.Fatal(q)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[
 {"attributes":{"language":"en","release":"English","hearing_impaired":true,"url":"https://www.opensubtitles.com/en/subtitles/1?token=sensitive"}},
 {"attributes":{"language":"fr","hearing_impaired":true,"url":"https://www.opensubtitles.com/en/subtitles/2"}},
 {"attributes":{"language":"en","hearing_impaired":true,"url":"https://other.invalid/en/subtitles/3"}},
 {"attributes":{"language":"en","url":"https://www.opensubtitles.com/en/subtitles/4"}}
 ]}`))}, nil
	})
	got, err := searchSubtitles(t.Context(), transport, "test-key", v, "en", "accessible")
	if err != nil || len(got.Results) != 1 || got.Results[0].URL != "https://www.opensubtitles.com/en/subtitles/1" {
		t.Fatal(got, err)
	}
	v.track.EpisodeEnd = 8
	if _, err := searchSubtitles(t.Context(), transport, "test-key", v, "en", "accessible"); err == nil || calls != 1 {
		t.Fatal("searched combined video")
	}
	v.providerID = "movie-17"
	transport = func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Query().Get("tmdb_id") != "17" || r.URL.Query().Get("foreign_parts_only") != "only" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader("private"))}, nil
	}
	if _, err := searchSubtitles(t.Context(), transport, "test-key", v, "es", "forced"); err != errProvider || calls != 2 {
		t.Fatal("redirect followed or error leaked")
	}
}

func TestSubtitleQueuePermissionsAndPaging(t *testing.T) {
	var mux = http.NewServeMux()
	s := new(Service)
	d := snapshot{sources: []contract.Source{{ID: localID, Status: "connected"}}, subtitleIndex: func() []contract.SubtitleVideo { return make([]contract.SubtitleVideo, 101) }}
	s.registerSubtitleSearch(func(path string, fn func(http.ResponseWriter, *http.Request, snapshot, string)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { fn(w, r, d, "test") })
	})
	for _, path := range []string{"/v1/playback/subtitle-inventory?offset=100", "/v1/playback/files/abc/subtitle-search"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("member got %d", w.Code)
		}
	}
	req := httptest.NewRequest("GET", "/v1/playback/subtitle-inventory?offset=100", nil)
	req.Header.Set("X-Cask-Admin", "true")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || strings.Count(w.Body.String(), "\"track\"") != 1 {
		t.Fatal(w.Body)
	}
	d.sources[0].Status = "unavailable"
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 503 {
		t.Fatal("mount outage looked like healthy library")
	}
}

func TestSubtitleRanking(t *testing.T) {
	v := &localVideo{providerID: "series-42", path: "private/Show.S02E07.WEB-DL.1080p.mkv", track: contract.PlaybackTrack{Season: 2, Episode: 7}}
	transport := subtitleTransport(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.String(), "Show") || strings.Contains(r.URL.String(), "private") {
			t.Fatal("sent local name")
		}
		var rows []string
		for _, name := range []string{"Show.S02E08", "Show.S02E07E08", "Show.S02E07.BluRay.720p", "No labels", "WEB-DL", "a", "b", "c", "d", "e", "f", "g", "h", "Show S02E07 WEBDL 1080p.srt"} {
			rows = append(rows, `{"attributes":{"language":"en","release":"`+name+`","url":"https://www.opensubtitles.com/en/subtitles/1","files":[{"file_id":1}]}}`)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[` + strings.Join(rows, ",") + `]}`))}, nil
	})
	out, err := searchSubtitles(t.Context(), transport, "key", v, "en", "full")
	if err != nil || len(out.Results) != 10 || out.Results[0].MatchScore != 100 || out.Results[0].Selection == "" || out.Results[1].MatchScore != 20 || out.Results[2].Release != "No labels" {
		t.Fatal(out, err)
	}
	for _, c := range out.Results {
		if strings.Contains(c.Release, "E08") {
			t.Fatal("wrong scope", c)
		}
	}
	var c contract.SubtitleCandidate
	scoreSubtitle(subtitleWords("Movie.Director's.Cut.Blu-ray.1080p.mkv"), "Movie.Theatrical.WEB-DL.1080p", &c)
	if c.MatchScore != -50 || len(c.MatchReasons) != 3 {
		t.Fatal(c)
	}
	tie := rankSubtitles([]contract.SubtitleCandidate{{Downloads: 1}, {Downloads: 10}})
	if tie[0].Downloads != 10 {
		t.Fatal(tie)
	}
}
