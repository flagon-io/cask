package discovery

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTitleCredits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/4/aggregate_credits":
			w.Write([]byte(`{"id":4,"cast":[{"id":2,"name":"Star","profile_path":"/x.jpg","roles":[{"character":"Pilot"}]},{"id":2,"name":"Duplicate"},{"id":7,"name":"Filtered","adult":true}],"crew":[{"id":8,"name":"Someone","job":"Gaffer"},{"id":9,"name":"Writer","jobs":[{"job":"Screenplay"}],"profile_path":"//bad/x.jpg"}]}`))
		case "/movie/4/credits":
			w.Write([]byte(`{"id":5,"cast":[],"crew":[]}`))
		default:
			t.Error("wrong path")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	provider, err := newTMDB(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	v, err := provider.credits(t.Context(), "token", "series", 4)
	if err != nil || len(v.Cast) != 1 || v.Cast[0].Role != "Pilot" || v.Cast[0].Portrait == "" || len(v.Crew) != 2 || v.Crew[0].Role != "Screenplay" || v.Crew[0].Portrait != "" {
		t.Fatal(v, err)
	}
	_, err = provider.credits(t.Context(), "token", "movie", 4)
	assertStatus(t, err, 503)
}

func TestFilmographyPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/person/8/combined_credits" {
			t.Error("wrong person")
		}
		cast := []map[string]any{{"id": 30, "title": "Hidden", "adult": true, "media_type": "movie", "popularity": 999}}
		for id := 1; id <= 20; id++ {
			cast = append(cast, map[string]any{"id": id, "title": "Film", "media_type": "movie", "popularity": id})
		}
		crew := []map[string]any{{"id": 20, "title": "Duplicate", "media_type": "movie"}, {"id": 20, "name": "Series", "media_type": "tv", "popularity": 21}}
		json.NewEncoder(w).Encode(map[string]any{"id": 8, "cast": cast, "crew": crew})
	}))
	defer server.Close()
	provider, err := newTMDB(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	first, err := provider.filmography(t.Context(), "token", 8, 1)
	if err != nil || first.TotalPages != 2 || len(first.Items) != 20 || first.Items[0].Kind != "series" || first.Items[1].TMDBID != 20 {
		t.Fatal(first, err)
	}
	last, err := provider.filmography(t.Context(), "token", 8, 2)
	if err != nil || len(last.Items) != 1 || last.Items[0].TMDBID != 1 {
		t.Fatal(last, err)
	}
}
