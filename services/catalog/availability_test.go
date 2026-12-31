package catalog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestMoviePartRecovery(t *testing.T) {
	key := contract.MovieFileKey("movies/Film/Disc 1.mp4", 1, 20, 32, 40)
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 42}}, RecoverParts: []string{key}}
	if !validLookup(q) {
		t.Fatal("rejected movie parts")
	}
	for _, keys := range [][]string{{}, {key, key}, {"invalid"}} {
		invalid := q
		invalid.RecoverParts = keys
		if validLookup(invalid) {
			t.Fatal("invalid keys")
		}
	}
	count := 1
	part := contract.Item{SourceID: localID, Kind: "movie", TMDBID: 42, MoviePartIssue: true, FileCount: &count, MoviePartKeys: q.RecoverParts}
	for _, test := range []struct{ source, health, want string }{
		{"local", "connected", "on_server"}, {"radarr", "connected", "managed"}, {"plex", "connected", "on_server"}, {"radarr", "unavailable", "unknown"}, {"", "", "no_match"},
	} {
		data := snapshot{sources: []contract.Source{{ID: localID, Kind: "local", Status: "connected"}}, items: []contract.Item{part}}
		if test.source != "" {
			data.sources = append(data.sources, contract.Source{ID: "second", Kind: test.source, Status: test.health})
			if test.health == "connected" {
				data.items = append(data.items, contract.Item{Kind: "movie", TMDBID: 42, SourceID: "second"})
			}
		}
		if state := matchAvailability(data, q, true).Items[0].State; state != "unknown" {
			t.Fatal("ordinary scan ignored incomplete set")
		}
		if excludeMovieParts(&data, 43, q.RecoverParts) || excludeMovieParts(&data, 42, []string{"other"}) {
			t.Fatal("discounted another set")
		}
		count = 2
		if excludeMovieParts(&data, 42, q.RecoverParts) {
			t.Fatal("discounted unknown file")
		}
		count = 1
		if !excludeMovieParts(&data, 42, q.RecoverParts) || matchAvailability(data, q, true).Items[0].State != test.want {
			t.Fatal(test)
		}
	}
}

func TestEmptySeriesRecovery(t *testing.T) {
	id := contract.LibraryItemID("series", "TV", "Show (2024)")
	identity := contract.MediaIdentity{Kind: "series", TMDBID: 42, TVDBID: 84, Season: 1, Episode: 1}
	q := contract.AvailabilityQuery{RecoverSeries: &contract.SeriesRecovery{ItemID: id, Inode: 31}, Items: []contract.MediaIdentity{identity}}
	prior := savedMatch{Kind: "series", TMDBID: 42, TVDBID: 84, Anchor: matchDigest(id, "31")}
	check := func(data snapshot, saved savedMatch, want string) {
		t.Helper()
		v := matchAvailability(data, q, true)
		attachSeriesLinks(data, v, false)
		verifySeriesRecovery(data, v, *q.RecoverSeries, saved)
		if v.Items[0].LinkedSeriesID != want {
			t.Fatal(v)
		}
	}
	if !validLookup(q) {
		t.Fatal("invalid recovery lookup")
	}
	check(snapshot{}, prior, id)
	check(snapshot{}, savedMatch{}, "")
	for _, change := range []func(*savedMatch){
		func(m *savedMatch) { m.Kind = "movie" },
		func(m *savedMatch) { m.TMDBID++ },
		func(m *savedMatch) { m.TVDBID++ },
		func(m *savedMatch) { m.Anchor = matchDigest(id, "32") },
	} {
		changed := prior
		change(&changed)
		check(snapshot{}, changed, "")
	}
	check(snapshot{items: []contract.Item{{SourceID: localID, Kind: "series", ID: id}}}, prior, "")
	check(snapshot{items: []contract.Item{{SourceID: localID, Kind: "series", TMDBID: 42, AmbiguousEpisodes: true}}}, prior, "")
	check(snapshot{sources: []contract.Source{{ID: "remote", Kind: "sonarr", Status: "connected"}}, items: []contract.Item{{SourceID: "remote", Kind: "series", TMDBID: 42}}}, prior, "")
	check(snapshot{sources: []contract.Source{{ID: "remote", Kind: "plex", Status: "unavailable"}}}, prior, "")
	q.Items = append(q.Items, identity)
	q.Items[1].TMDBID++
	if validLookup(q) {
		t.Fatal("accepted mixed titles")
	}
	q.Items = q.Items[:1]
	q.RecoverSeries.Inode = 0
	if validLookup(q) {
		t.Fatal("accepted missing folder identity")
	}
}

func TestSeriesConflictBlocksAvailability(t *testing.T) {
	for _, ids := range [][2]int{{10, 201}, {11, 200}} {
		conflict := contract.Item{Kind: "series", SourceID: "manager", TMDBID: ids[0], TVDBID: ids[1]}
		exact := contract.Item{Kind: "series", SourceID: "server", TMDBID: 10, TVDBID: 200,
			Players: []contract.PlayerLink{{SourceID: "server"}}, IndexedEpisodes: map[[2]int]bool{{1, 1}: true}}
		data := snapshot{sources: []contract.Source{
			{ID: "server", Kind: "plex", Status: "connected"},
			{ID: "manager", Kind: "sonarr", Status: "connected"},
		}}
		for _, rows := range [][]contract.Item{{conflict}, {exact, conflict}, {conflict, exact}} {
			data.items = rows
			for _, ep := range []int{0, 1} {
				id := contract.MediaIdentity{Kind: "series", TMDBID: 10, TVDBID: 200, Season: ep, Episode: ep}
				q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{id}}
				for _, result := range []contract.AvailabilityResult{matchAvailability(data, q, false), matchAvailability(data, q, true), upgradeAvailability(data, q)} {
					if got := result.Items[0]; got.State != "unknown" || len(got.Players) != 0 {
						t.Fatalf("conflict %v episode %d: %+v", ids, ep, got)
					}
				}
			}
			if len(rows) == 2 && ids[0] == 10 {
				q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "series", TMDBID: 10}}}
				if got := matchAvailability(data, q, false).Items[0]; got.State != "unknown" || len(got.Players) != 0 {
					t.Fatalf("ambiguous TMDB-only query: %+v", got)
				}
			}
		}
	}
}

func TestUpgradeManagerConflict(t *testing.T) {
	for _, kind := range []string{"movie", "series"} {
		manager := "radarr"
		m := contract.MediaIdentity{Kind: kind, TMDBID: 55}
		if kind == "series" {
			manager = "sonarr"
			m.Season = 1
			m.Episode = 1
		}
		q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{m}}
		data := snapshot{sources: []contract.Source{{ID: "a", Kind: "local", Status: "connected"}, {ID: "b", Kind: manager, Status: "connected"}}, items: []contract.Item{{SourceID: "a", Kind: kind, TMDBID: 55, IndexedEpisodes: map[[2]int]bool{{1, 1}: true}}, {SourceID: "b", Kind: kind, TMDBID: 55}}}
		if matchAvailability(data, q, true).Items[0].State != "on_server" || upgradeAvailability(data, q).Items[0].State != "managed" {
			t.Fatal("library hid manager conflict")
		}
		data.items = data.items[:1]
		if upgradeAvailability(data, q).Items[0].State != "upgrade_clear" {
			t.Fatal("owned file blocked")
		}
		data.sources[1].Status = "offline"
		if upgradeAvailability(data, q).Items[0].State != "unknown" {
			t.Fatal("offline manager")
		}
	}
}

func TestLargeMovieQuery(t *testing.T) {
	var q contract.AvailabilityQuery
	for i := range 500 {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "movie", TMDBID: 2000000000 + i})
	}
	if !validLookup(q) {
		t.Fatal("large selection rejected")
	}
	q.Items[499].Kind = "series"
	if validLookup(q) {
		t.Fatal("mixed source exceeded its bound")
	}
	q.Items[499].Kind = "movie"
	q.Items = append(q.Items, contract.MediaIdentity{Kind: "movie", TMDBID: 1})
	if validLookup(q) {
		t.Fatal("oversized lookup accepted")
	}
}

func TestLocalMovieEditionAvailability(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "Movies", "Film (2021) {tmdb-42}")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Film {edition-Extended}.mkv", "Film {edition-Not a label}.webm", "Film.Final.Cut.mp4"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte("movie"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	src, items := localScan(t.Context(), dir)
	v := matchAvailability(snapshot{sources: []contract.Source{src}, items: items}, contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 42}}}, true)
	if got := v.Items[0]; got.State != "on_server" || len(got.MovieEditions) != 1 || got.MovieEditions[0] != "extended" {
		t.Fatal(got)
	}
}

func TestFolderVersionLabels(t *testing.T) {
	const group = "Film (2021) {tmdb-42}"
	for _, tc := range []struct {
		name, label string
	}{
		{group + " - Theatrical [1080p].mkv", "Theatrical"},
		{group + " - 4K HEVC - Director's Cut.webm", "Director's Cut"},
		{group + " - Extended Theatrical.mkv", ""},
		{group + " - Extended preview.mkv", ""},
		{"Other (2021) - Extended.mkv", ""},
		{"Film (2021) - Extended.mkv", ""},
		{"nested/" + group + " - Extended.mkv", ""},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "Movies", group, tc.name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		files := map[string]*localVideo{}
		_, items := indexLibrary(t.Context(), dir, files)
		if len(items) != 1 || len(files) != 1 || len(items[0].EditionKeys) != 0 || (len(items[0].MovieEditions) > 0) != (tc.label != "") {
			t.Fatal(tc.name, items)
		}
		for _, file := range files {
			if file.track.Edition != tc.label {
				t.Fatal(tc.name, file.track.Edition)
			}
		}
	}
}

func TestMovieEditionIsolation(t *testing.T) {
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{
		{Kind: "movie", TMDBID: 1, MovieEdition: "extended"},
		{Kind: "movie", TMDBID: 1, MovieEdition: "theatrical"},
		{Kind: "movie", TMDBID: 1},
	}}
	local := contract.Source{Kind: "local", ID: "local", Status: "connected"}
	count := 1
	data := snapshot{sources: []contract.Source{local}, items: []contract.Item{
		{Kind: "movie", SourceID: local.ID, TMDBID: 1, FileCount: &count, MovieEditions: []string{"extended"}},
	}}
	check := func(other string) {
		t.Helper()
		v := matchAvailability(data, q, true)
		for i, want := range []string{"on_server", other, "on_server"} {
			if got := v.Items[i]; got.MediaIdentity != q.Items[i] || got.State != want {
				t.Fatalf("item %d: %+v want %s", i, got, want)
			}
		}
	}
	check("no_match")
	count++
	check("on_server")
	count--
	data.items = append(data.items, data.items[0])
	check("on_server")
	data.items = data.items[:1]
	data.sources = append(data.sources, contract.Source{Kind: "radarr", ID: "manager"})
	check("on_server")
	data.sources[1].Status = "connected"
	check("no_match")
	data.items = append(data.items, contract.Item{Kind: "movie", SourceID: "manager", TMDBID: 1})
	check("on_server")
	data.sources[1].Kind = "plex"
	check("on_server")
	q.Items[0].MovieEdition = "other"
	if validLookup(q) {
		t.Fatal("invalid cut accepted")
	}
}
