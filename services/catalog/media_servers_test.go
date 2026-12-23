package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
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
			if r.Header.Get("Authorization") != `MediaBrowser Token="jelly-secret"` || r.URL.Query().Get("Fields") != "ProviderIds,Genres,DateCreated" {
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
	want := []string{"on_server", "on_server", "unknown", "on_server", "no_match", "on_server", "managed"}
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
