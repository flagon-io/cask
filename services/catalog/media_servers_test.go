package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestMediaServerAvailability(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation")
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/plex/library/sections":
			if r.Header.Get("X-Plex-Token") != "plex-secret" {
				t.Error("missing Plex authentication")
			}
			w.Write([]byte(`{"MediaContainer":{"size":1,"Directory":[{"key":"7","type":"movie"}]}}`))
		case "/plex/library/sections/7/all":
			if r.Header.Get("X-Plex-Token") != "plex-secret" || r.URL.Query().Get("includeGuids") != "1" {
				t.Error("incorrect Plex request")
			}
			switch r.Header.Get("X-Plex-Container-Start") {
			case "0":
				w.Write([]byte(`{"MediaContainer":{"size":1,"offset":0,"totalSize":2,"Metadata":[{"ratingKey":"9","type":"movie","title":"Modern","Guid":[{"id":"tmdb://11"}]}]}}`))
			case "1":
				w.Write([]byte(`{"MediaContainer":{"size":1,"offset":1,"totalSize":2,"Metadata":[{"ratingKey":"10","type":"movie","title":"Legacy","guid":"com.plexapp.agents.themoviedb://12?lang=en"}]}}`))
			default:
				t.Error("unexpected page")
				w.WriteHeader(400)
			}
		case "/jellyfin/Items":
			if r.Header.Get("Authorization") != `MediaBrowser Token="jelly-secret"` || r.URL.Query().Get("Fields") != "ProviderIds,Genres,DateCreated,MediaSources" {
				t.Error("incorrect Jellyfin request")
			}
			switch r.URL.Query().Get("StartIndex") {
			case "0":
				w.Write([]byte(`{"Items":[{"Id":"0123456789abcdef0123456789abcdef","Name":"TVDB only","Type":"Series","ProviderIds":{"Tvdb":"21"}},{"Id":"0123456789abcdef0123456789abcdee","Name":"Conflict","Type":"Series","ProviderIds":{"Tmdb":"13","Tvdb":"22"}}],"TotalRecordCount":3,"StartIndex":0}`))
			case "2":
				w.Write([]byte(`{"Items":[{"Id":"0123456789abcdef0123456789abcded","Name":"Virtual","Type":"Movie","LocationType":"Virtual","ProviderIds":{"Tmdb":"15"}}],"TotalRecordCount":3,"StartIndex":2}`))
			default:
				t.Error("unexpected page")
				w.WriteHeader(400)
			}
		case "/sonarr/api/v3/series":
			w.Write([]byte(`[{"id":1,"title":"Managed","tvdbId":23,"monitored":true}]`))
		default:
			w.WriteHeader(503)
		}
	}))
	defer fixture.Close()
	s, err := New(Config{Sources: []SourceConfig{
		{ID: "plex", Name: "Plex", Kind: "plex", URL: fixture.URL + "/plex", APIKey: "plex-secret"},
		{ID: "jellyfin", Name: "Jellyfin", Kind: "jellyfin", URL: fixture.URL + "/jellyfin", APIKey: "jelly-secret"},
		{ID: "sonarr", Name: "Sonarr", Kind: "sonarr", URL: fixture.URL + "/sonarr", APIKey: "arr"},
		{ID: "radarr", Name: "Unavailable", Kind: "radarr", URL: fixture.URL + "/down", APIKey: "arr"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{
		{Kind: "movie", TMDBID: 11}, {Kind: "movie", TMDBID: 12}, {Kind: "movie", TMDBID: 15},
		{Kind: "series", TMDBID: 10, TVDBID: 21}, {Kind: "series", TMDBID: 10, TVDBID: 22},
		{Kind: "series", TMDBID: 13, TVDBID: 22}, {Kind: "series", TMDBID: 14, TVDBID: 23},
	}}
	got, err := s.Availability(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"on_server", "on_server", "unknown", "on_server", "unknown", "on_server", "managed"}
	for i, state := range want {
		if got.Items[i].State != state {
			t.Errorf("match %d: %s != %s", i, got.Items[i].State, state)
		}
	}
	inv, err := s.Page(context.Background(), contract.Filter{Limit: 25})
	if err != nil || inv.Total != 5 {
		t.Fatal(inv, err)
	}
}
func TestPlexDuplicatePagination(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/library/sections" {
			w.Write([]byte(`{"MediaContainer":{"size":1,"Directory":[{"key":"7","type":"movie"}]}}`))
			return
		}
		w.Write([]byte(`{"MediaContainer":{"size":1,"totalSize":2,"Metadata":[{"ratingKey":"9","type":"movie","title":"Repeated"}]}}`))
	}))
	defer fixture.Close()
	if _, err := inventoryFromSource(context.Background(), newSourceClient(), SourceConfig{ID: "plex", Name: "Plex", Kind: "plex", URL: fixture.URL, APIKey: "secret"}); err == nil {
		t.Fatal("repeated page accepted")
	}
}

func TestEmbyIndependentConnections(t *testing.T) {
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/prefix/emby/Items" || r.Header.Get("X-Emby-Token") != "emby-secret" || r.Header.Get("Authorization") != "" || r.URL.Query().Has("api_key") {
			t.Error("wrong route or credentials")
			w.WriteHeader(401)
			return
		}
		if r.URL.Query().Get("StartIndex") == "0" {
			w.Write([]byte(`{"Items":[{"Id":"42","Type":"Movie","Name":"Local film","ProviderIds":{"Tmdb":"992"}}],"TotalRecordCount":2}`))
		} else {
			w.Write([]byte(`{"Items":[{"Id":"43","Type":"Series","Name":"Remote show","ProviderIds":{"Tmdb":"993"},"IsPlaceHolder":true}],"TotalRecordCount":2}`))
		}
	}))
	defer fixture.Close()
	s, err := New(Config{Sources: []SourceConfig{
		{ID: "one", Name: "Emby", Kind: "emby", URL: fixture.URL + "/prefix", APIKey: "emby-secret"},
		{ID: "two", Name: "Emby 2", Kind: "emby", URL: fixture.URL + "/prefix/emby/", APIKey: "emby-secret"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Page(t.Context(), contract.Filter{})
	if err != nil || p.Total != 2 || p.Items[0].ID == p.Items[1].ID {
		t.Fatalf("%+v %v", p, err)
	}
	got, err := s.Availability(t.Context(), contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 992}, {Kind: "series", TMDBID: 993}}})
	if err != nil || got.Items[0].State != "on_server" || got.Items[1].State != "no_match" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestRemoteEditionPresence(t *testing.T) {
	for _, kind := range []string{"plex", "jellyfin", "emby"} {
		t.Run(kind, func(t *testing.T) {
			fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || strings.Contains(r.URL.String(), "fixture-secret") {
					t.Error("unsafe request")
				}
				switch r.URL.Path {
				case "/identity":
					w.Write([]byte(`{"MediaContainer":{"machineIdentifier":"server"}}`))
				case "/library/sections":
					w.Write([]byte(`{"MediaContainer":{"size":1,"Directory":[{"key":"1","type":"movie"}]}}`))
				case "/library/sections/1/all":
					w.Write([]byte(`{"MediaContainer":{"size":3,"Metadata":[
						{"ratingKey":"1","type":"movie","title":"Film","editionTitle":"Extended Edition","Guid":[{"id":"tmdb://1"}]},
						{"ratingKey":"2","type":"movie","title":"Film","editionTitle":"Director’s Cut [2160p HEVC]","Guid":[{"id":"tmdb://1"}]},
						{"ratingKey":"3","type":"movie","title":"The Final Cut","editionTitle":"private-notes Extended Theatrical","Guid":[{"id":"tmdb://2"}]}
					]}}`))
				case "/Items", "/emby/Items":
					if !strings.Contains(r.URL.Query().Get("Fields"), "MediaSources") {
						t.Error("missing media sources")
					}
					first, second := "1", "2"
					if kind == "jellyfin" {
						first, second = strings.Repeat("1", 32), strings.Repeat("2", 32)
					}
					w.Write([]byte(`{"TotalRecordCount":2,"Items":[
						{"Id":"` + first + `","ServerId":"server","Name":"Film","Type":"Movie","ProviderIds":{"Tmdb":"1"},"MediaSources":[{"Name":"Extended Edition","Path":"/private-notes/movie.mkv"},{"Name":"1080p HEVC - Director's Cut"},{"Name":"Extended"},{"Name":"Not Theatrical"}]},
						{"Id":"` + second + `","ServerId":"server","Name":"Final Cut","Type":"Movie","ProviderIds":{"Tmdb":"2"},"MediaSources":[{"Name":"Final Cut"},{"Name":"Final Cut - 1080p"},{"Name":"private-notes Extended Theatrical"}]}
					]}`))
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer fixture.Close()
			src := SourceConfig{ID: "home", Name: "Home", Kind: kind, URL: fixture.URL, APIKey: "fixture-secret"}
			if kind != "plex" {
				src.PlayerURL = "https://watch.example.test"
			}
			s, err := New(Config{Sources: []SourceConfig{src}})
			if err != nil {
				t.Fatal(err)
			}
			q := contract.AvailabilityQuery{Items: []contract.MediaIdentity{{Kind: "movie", TMDBID: 1, MovieEdition: "theatrical"}}}
			result, err := s.Availability(t.Context(), q)
			if err != nil {
				t.Fatal(err)
			}
			got := result.Items[0]
			if got.State != "on_server" || !slices.Equal(got.MovieEditions, []string{"directors_cut", "extended"}) {
				t.Fatal(got)
			}
			if kind == "plex" {
				if len(got.Players) != 2 || got.Players[0].URL == got.Players[1].URL || got.Players[0].MovieEditions[0] != "extended" || got.Players[1].MovieEditions[0] != "directors_cut" {
					t.Fatal(got.Players)
				}
			} else if len(got.Players) != 1 || !slices.Equal(got.Players[0].MovieEditions, got.MovieEditions) {
				t.Fatal(got.Players)
			}
			q.Items[0].TMDBID = 2
			unknown, err := s.Availability(t.Context(), q)
			if err != nil || len(unknown.Items[0].MovieEditions) != 0 {
				t.Fatal(unknown, err)
			}
			page, err := s.Page(t.Context(), contract.Filter{Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(page)
			if err != nil || strings.Contains(string(b), "private-notes") || strings.Contains(string(b), "fixture-secret") {
				t.Fatal("private metadata returned")
			}
		})
	}
}
