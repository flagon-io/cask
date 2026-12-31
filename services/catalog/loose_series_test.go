package catalog

import (
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestLooseSeriesPlaybackAndAvailability(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"TV/Sea (2020) {tmdb-42} - S01E02-E03.mkv",
		"TV/Sea (2020) {tmdb-42}.1x01.webm",
		"TV/Sea (2020) {tmdb-42} S02E01.mp4",
		"TV/Sea (2020) {tmdb-42} S01E04.S01E06.mp4",
		"TV/Sea (2020) {tmdb-42} S01E05 {tmdb-43}.mp4",
		"TV/Sea (2020) {tmdb-42} S01E06.trailer.webm",
		"TV/Sea (2020) {tmdb-42} S01E07.sample.mp4",
		"TV/S01E08.mp4",
		"TV/Other.S01E01.mp4",
	} {
		collectionFile(t, root, name)
	}
	s, err := Open(filepath.Join(t.TempDir(), "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.WithLibrary(root)
	data := s.scanFiles(t.Context(), Config{}, map[string]*localVideo{})
	if len(data.items) != 2 || len(data.files) != 4 {
		t.Fatalf("unexpected groups or playable files: %+v %d", data.items, len(data.files))
	}
	list, err := s.playlist(data.files, "viewer", "series-42")
	if err != nil || len(list.Tracks) != 3 {
		t.Fatal(list, err)
	}
	for i, want := range [][3]int{{1, 1, 0}, {1, 2, 3}, {2, 1, 0}} {
		track := list.Tracks[i]
		if [3]int{track.Season, track.Episode, track.EpisodeEnd} != want {
			t.Fatal(track)
		}
		f, err := data.files[track.ID].open(root)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	q := contract.AvailabilityQuery{}
	for n := 1; n <= 4; n++ {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: 42, Season: 1, Episode: n})
	}
	out := matchAvailability(data, q, true)
	for i, want := range []string{"on_server", "on_server", "on_server", "unknown"} {
		if out.Items[i].State != want {
			t.Fatal(out)
		}
	}
}

func TestLooseSeriesMatch(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "catalog.json")
	scan := func() (*Service, snapshot) {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.WithLibrary(root)
		return s, s.scanFiles(ctx, Config{}, map[string]*localVideo{})
	}
	const title = "My Show (2020)"
	collectionFile(t, root, "TV Shows/"+title+".S01E01.mp4")
	s, data := scan()
	if len(data.items) != 1 {
		t.Fatal(data.items)
	}
	item := data.items[0]
	if item.Title != "My Show" || item.Year != 2020 || item.MatchToken == "" {
		t.Fatal(item)
	}
	match := contract.VerifiedMatch{LocalMatchChange: contract.LocalMatchChange{ItemID: item.ID, Token: item.MatchToken, Kind: "series", TMDBID: 42}, Title: "My Show", Year: 2020}
	if code := s.saveMatches(ctx, []contract.VerifiedMatch{match}); code != 200 {
		t.Fatal(code)
	}
	collectionFile(t, root, "TV Shows/"+title+"/Show.S01E02.mp4")
	collectionFile(t, root, "Series/"+title+".S01E03.mp4")
	_, data = scan()
	if len(data.items) != 3 {
		t.Fatal(data.items)
	}
	q := contract.AvailabilityQuery{}
	for n := 1; n <= 3; n++ {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: 42, Season: 1, Episode: n})
	}
	out := matchAvailability(data, q, true)
	if out.Items[0].State != "on_server" || out.Items[1].State != "no_match" || out.Items[2].State != "no_match" {
		t.Fatal(out)
	}
	upgrade := upgradeAvailability(data, q).Items[0]
	if upgrade.LocalSeriesID != "" || upgrade.LinkedSeriesID != "" {
		t.Fatal("shared directory granted upgrade access", upgrade)
	}
	collectionFile(t, root, "TV Shows/"+title+".S01E04.mp4")
	s, data = scan()
	for _, show := range data.items {
		if show.TMDBID != 0 {
			t.Fatal("new loose file inherited a match", show)
		}
	}
	if code := s.saveMatches(ctx, []contract.VerifiedMatch{match}); code == 200 {
		t.Fatal("accepted stale selection")
	}
}
