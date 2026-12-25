package catalog

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestPartialServerSeason(t *testing.T) {
	const jellyID = "0123456789abcdef0123456789abcdef"
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation")
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/plex/library/metadata/42/allLeaves":
			if r.Header.Get("X-Plex-Token") != "fixture-plex" {
				t.Error("missing Plex token")
			}
			w.Write([]byte(`{"MediaContainer":{"offset":0,"totalSize":2,"size":2,"Metadata":[{"ratingKey":"101","parentIndex":1,"index":1,"type":"episode"},{"ratingKey":"103","parentIndex":1,"index":3,"type":"episode"}]}}`))
		case "/emby/Shows/42/Episodes", "/jellyfin/Shows/" + jellyID + "/Episodes":
			if r.Header.Get("X-Emby-Token") != "fixture-emby" && r.Header.Get("Authorization") != `MediaBrowser Token="fixture-jellyfin"` {
				t.Error("missing server token")
			}
			if r.URL.Query().Get("StartIndex") == "0" {
				w.Write([]byte(`{"TotalRecordCount":3,"StartIndex":0,"Items":[{"Id":"101","Type":"Episode","ParentIndexNumber":1,"IndexNumber":1},{"Id":"102","Type":"Episode","ParentIndexNumber":1,"IndexNumber":2,"LocationType":"Virtual"}]}`))
			} else {
				w.Write([]byte(`{"TotalRecordCount":3,"StartIndex":2,"Items":[{"Id":"103","Type":"Episode","ParentIndexNumber":1,"IndexNumber":3,"IndexNumberEnd":4}]}`))
			}
		case "/broken/emby/Shows/42/Episodes":
			w.Write([]byte(`{"TotalRecordCount":3,"StartIndex":0,"Items":[]}`))
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer fixture.Close()
	for _, name := range []string{"plex", "jellyfin", "emby", "broken"} {
		t.Run(name, func(t *testing.T) {
			kind, id := name, "42"
			if name == "broken" {
				kind = "emby"
			}
			if kind == "jellyfin" {
				id = jellyID
			}
			src := SourceConfig{ID: name, URL: fixture.URL + "/" + name, Name: name, APIKey: "fixture-" + name, Kind: kind}
			cfg := Config{Sources: []SourceConfig{src}}
			s, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			data := snapshot{sources: []contract.Source{{ID: name, Kind: kind, Status: "connected"}}, items: []contract.Item{serverItem(src, id, "series", "Fixture", 2024, 99, 0)}}
			q := contract.AvailabilityQuery{}
			for i := 1; i <= 4; i++ {
				q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: 99, Season: 1, Episode: i})
			}
			if matchAvailability(data, q, true).Items[1].State != "unknown" {
				t.Fatal("series alone is insufficient")
			}
			data.at = time.Now()
			s.cache = data
			view, err := s.seasonView(t.Context(), contract.SeasonLookup{TMDBID: 99, Season: 1, Episodes: []int{1, 2, 3, 4}})
			if err != nil || len(view.Items) != 4 || data.items[0].IndexedEpisodes != nil {
				t.Fatal("season view mutated cache", err)
			}
			s.probeEpisodes(t.Context(), cfg, data, q)
			got := matchAvailability(data, q, true)
			for i, match := range got.Items {
				if view.Items[i].State != match.State {
					t.Fatal("coverage differs from probe", view, got)
				}
			}
			if kind == "plex" {
				count := 3
				data.items[0].FileCount = &count
				s.probeEpisodes(t.Context(), cfg, data, q)
				if matchAvailability(data, q, true).Items[1].State != "unknown" {
					t.Fatal("conflicting Plex counts must block submission")
				}
			}
			if name == "broken" {
				if got.Items[1].State != "unknown" {
					t.Error("incomplete response must block submission")
				}
				return
			}
			if got.Items[0].State != "on_server" || got.Items[1].State != "no_match" || got.Items[2].State != "on_server" || kind != "plex" && got.Items[3].State != "on_server" {
				t.Fatal(got)
			}
		})
	}
}
