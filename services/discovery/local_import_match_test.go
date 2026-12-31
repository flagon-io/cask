package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestIntakeLabels(t *testing.T) {
	for _, name := range []string{
		"batch/S01E01.mkv", "My Folder/private.webm", "Film.mp4",
		"Show.S01E01E03.mkv", "Show.S01E01-E09.mkv", "Show.S00E01E02.mkv", "Wrong (2021)/Show.S01E02.mkv",
		"Show/Season 2/Show.S01E02.mkv", "Show.S02/Other.S02E01.mkv",
		"Film (2021)/Film.2022.mp4", "Other (2021)/Film.2021.mp4",
		"Film (2021) {tmdb-12}/Film (2021) [tmdbid-13].mp4",
		"Film (2021) Unrated/Film.2021.Extended.mkv", "Film.2021.Extended.Unrated.mkv", "Film.2021.1080p.CD2.mp4",
	} {
		if l, c, ok := parseIntakeLabel("imports/" + name); ok {
			t.Errorf("%q matched %+v %+v", name, l, c)
		}
	}
	for _, name := range []string{"Show.S01E02.mkv", "Show.S01/S01E02.webm", "Show/Season 01/S01E02.mkv"} {
		l, c, ok := parseIntakeLabel("imports/" + name)
		if !ok || l.title != "show" || c.Kind != "series" || c.Season != 1 || c.Episode != 2 {
			t.Errorf("missed %q", name)
		}
	}
	for _, name := range []string{"Film (2021)/Film.mp4", "Film.2021.WEB-DL.1080p.mp4", "Film (2021).mp4"} {
		l, c, ok := parseIntakeLabel("imports/" + name)
		if !ok || l.title != "film" || l.year != "2021" || c.Kind != "movie" {
			t.Errorf("missed %q", name)
		}
	}
}

func TestLocalImportMatching(t *testing.T) {
	const movie = `{"id":12,"title":"Film","release_date":"2022-01-01"}`
	const show = `{"id":42,"name":"The Show","first_air_date":"2020-01-01"}`
	var reads, seriesSearches, seasonReads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		q := r.URL.Query()
		switch r.URL.Path {
		case "/search/movie":
			switch q.Get("query") {
			case "film":
				fmt.Fprint(w, `{"results":[{"id":99,"title":"Film","release_date":"2012-01-01"},`+movie+`],"total_pages":1}`)
			case "ambiguous":
				fmt.Fprintf(w, `{"results":[{"id":%s,"title":"Ambiguous","release_date":"2022-01-01"}],"total_pages":2}`, q.Get("page"))
			case "common":
				fmt.Fprint(w, `{"results":[{"id":37,"title":"Common","release_date":"2022-01-01"}],"total_pages":4}`)
			default:
				t.Error("unexpected search term", q.Get("query"))
			}
		case "/search/tv":
			seriesSearches.Add(1)
			if q.Get("query") != "the show" {
				t.Error("unexpected series search")
			}
			fmt.Fprint(w, `{"results":[`+show+`],"total_pages":1}`)
		case "/movie/12":
			fmt.Fprint(w, movie)
		case "/tv/42":
			fmt.Fprint(w, show)
		case "/tv/42/season/1":
			seasonReads.Add(1)
			fmt.Fprint(w, `{"season_number":1,"episodes":[
    {"name":"Start","season_number":1,"episode_number":1,"air_date":"2020-01-01"},
    {"name":"Return","season_number":1,"episode_number":2,"air_date":"2020-01-08"},
    {"name":"Later","season_number":1,"episode_number":3,"air_date":"2099-01-08"}]}`)
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer srv.Close()
	ctx := t.Context()
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(filepath.Join(t.TempDir(), "state.json"), srv.URL)
	must(err)
	must(s.SetEnvironmentToken("test-token"))
	must(s.ConfigureImports("/done", root, t.TempDir()))
	names := []string{
		"Film (2022) Extended Edition/Film.2022.Extended.1080p.mkv", "The Show (2020)/Season 01/S01E01.webm", "The.Show.2020.S01E02.mkv",
		"The.Show.2020.S01E03.mkv", "Ambiguous (2022).mkv", "Common (2022).mkv",
		"Other (2022) {tmdb-12}.mkv", "Private/opaque.webm", "Film (2022) [tmdbid-12].mkv",
		"The.Show.2020.S01E01E02.webm", "The.Show.2020.S01E01-E03.mkv",
	}
	for _, name := range names {
		p := filepath.Join(root, intakeDir, name)
		must(os.MkdirAll(filepath.Dir(p), 0700))
		must(os.WriteFile(p, []byte("fixture"), 0600))
	}
	files, err := s.localImportFiles(ctx)
	must(err)
	keys := map[string]string{}
	for _, f := range files.Files {
		keys[f.Name] = f.SourceKey
	}
	var selected []string
	for _, n := range names {
		if keys[n] == "" {
			t.Fatal("missing file", n)
		}
		selected = append(selected, keys[n])
	}
	match := func(ids []string) (contract.LocalImportMatches, error) {
		return s.matchLocalImports(ctx, contract.LocalImportMatchInput{SourceKeys: ids})
	}
	for _, invalid := range [][]string{nil, {selected[0], selected[0]}, {selected[0], strings.Repeat("f", 64)}} {
		if _, err := match(invalid); err == nil {
			t.Fatal("accepted invalid keys")
		}
	}
	if reads.Load() != 0 {
		t.Fatal("metadata read before selection validated")
	}
	out, err := match(selected[:8])
	must(err)
	if len(out.Items) != 8 {
		t.Fatal(out)
	}
	for i, item := range out.Items {
		if item.SourceKey != selected[i] || (i < 3) != (item.Choice != nil) || (i >= 3) != (item.Reason != "") {
			t.Fatalf("%q: %+v", names[i], item)
		}
	}
	if out.Items[0].Choice.MovieEdition != "extended" || out.Items[0].Choice.TMDBID != 12 ||
		out.Items[1].EpisodeTitle != "Start" || out.Items[2].Choice.Episode != 2 || seriesSearches.Load() != 1 || seasonReads.Load() != 1 {
		t.Fatal(out)
	}
	out, err = match([]string{selected[0], selected[8]})
	must(err)
	for _, item := range out.Items {
		if item.Choice != nil || !strings.Contains(item.Reason, "Multiple files") {
			t.Fatal(item)
		}
	}
	out, err = match(selected[9:])
	must(err)
	if out.Items[0].Choice == nil || out.Items[0].Choice.EpisodeEnd != 2 || out.Items[1].Choice != nil {
		t.Fatal("combined range with unaired episode", out)
	}
	out, err = match([]string{selected[2], selected[9]})
	must(err)
	if out.Items[0].Choice != nil || out.Items[1].Choice != nil {
		t.Fatal("overlap", out)
	}
	before := reads.Load()
	must(os.WriteFile(filepath.Join(root, intakeDir, names[1]), []byte("changed bytes"), 0600))
	if _, err := match(selected[:2]); err == nil || reads.Load() != before {
		t.Fatal("looked up stale selection")
	}
	if len(s.state.LocalImports) != 0 {
		t.Fatal("matching queued work")
	}
}
