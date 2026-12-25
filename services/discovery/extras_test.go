package discovery

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoverExtras(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing authentication")
		}
		switch r.URL.Path {
		case "/tv/1/videos":
			w.Write([]byte(`{"id":1,"results":[
 {"site":"YouTube","key":"teaser_0001","official":true,"type":"Teaser"},
 {"site":"YouTube","key":"older_00001","official":true,"type":"Trailer","published_at":"2024-03-10T00:00:00Z"},
 {"site":"YouTube","key":"newer_00001","official":true,"type":"Trailer","published_at":"2025-01-02T00:00:00Z"},
 {"site":"YouTube","key":"newer_00001","official":true,"type":"Trailer"},
 {"site":"YouTube","key":"not_safe&v=","official":true,"type":"Trailer"},
 {"site":"Other","key":"other_00001","official":true,"type":"Trailer"},
 {"site":"YouTube","key":"wrong_00001","official":true,"type":"Clip"},
 {"site":"YouTube","key":"unoff_00001","official":false,"type":"Trailer"}
 ]}`))
		case "/movie/2/videos":
			w.Write([]byte(`{"id":1,"results":[]}`))
		case "/person/3":
			w.Write([]byte(`{"id":3,"name":"Example","birthday":"1980-01-02","deathday":"invalid","biography":" Hello ","profile_path":"//unknown/path.jpg"}`))
		case "/person/4":
			w.Write([]byte(`{"id":4,"name":"Hidden","adult":true}`))
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	p, err := newTMDB(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.trailers(t.Context(), "fixture", "series", 1)
	if err != nil || len(out.Items) != 3 || out.Items[0].VideoID != "newer_00001" || out.Items[2].Type != "Teaser" {
		t.Fatal(out, err)
	}
	_, err = p.trailers(t.Context(), "fixture", "movie", 2)
	assertStatus(t, err, 503)
	v, err := p.person(t.Context(), "fixture", 3)
	if err != nil || v.Biography != "Hello" || v.Portrait != "" || v.Birthday != "1980-01-02" || v.Deathday != "" {
		t.Fatal(v, err)
	}
	_, err = p.person(t.Context(), "fixture", 4)
	assertStatus(t, err, 404)
}
