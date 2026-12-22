package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func fixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("provider mutation")
			w.WriteHeader(405)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-secret" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/configuration":
			_, _ = w.Write([]byte(`{"images":{}}`))
		case "/search/movie":
			if r.URL.Query().Get("query") != "movie & more" || r.URL.Query().Get("include_adult") != "false" {
				t.Error("incorrect search parameters")
			}
			_, _ = w.Write([]byte(`{"results":[{"id":1,"title":"Movie","release_date":"2024-01-01","poster_path":"/poster.jpg","backdrop_path":"/backdrop.jpg"},{"id":2,"title":"Adult","adult":true},{"id":3,"title":"Unsafe image","poster_path":"//host/a.jpg","backdrop_path":"//evil.example/a.jpg"}],"total_pages":1000}`))
		case "/tv/popular":
			_, _ = w.Write([]byte(`{"results":[{"id":1,"name":"Series","first_air_date":"2025-01-01"}],"total_pages":1}`))
		case "/movie/1":
			_, _ = w.Write([]byte(`{"id":1,"title":"Canonical movie","release_date":"2024-01-01"}`))
		case "/tv/1":
			_, _ = w.Write([]byte(`{"id":1,"name":"Canonical series"}`))
		default:
			w.WriteHeader(404)
		}
	}))
}
func assertStatus(t *testing.T, err error, want int) {
	t.Helper()
	if v, ok := err.(serviceError); !ok || v.status != want {
		t.Fatalf("got %v, want %d", err, want)
	}
}
func TestDiscoveryWorkflow(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	path := filepath.Join(t.TempDir(), "discovery", "state.json")
	s, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if s.Settings().Configured {
		t.Fatal("unexpected token")
	}
	_, err = s.configure(ctx, "wrong-token")
	assertStatus(t, err, 503)
	if s.Settings().Configured {
		t.Fatal("failed token persisted")
	}
	settings, err := s.configure(ctx, "test-secret")
	if err != nil || !settings.Configured {
		t.Fatal(settings, err)
	}
	b, _ := json.Marshal(settings)
	if strings.Contains(string(b), "test-secret") {
		t.Fatal("token exposed")
	}
	result, err := s.provider.search(ctx, s.token(), "movie", "movie & more", 1)
	if err != nil || len(result.Items) != 2 || result.TotalPages != 500 || result.Items[0].Year != "2024" || result.Items[1].PosterURL != "" || result.Items[0].BackdropURL != "https://image.tmdb.org/t/p/w1280/backdrop.jpg" || result.Items[1].BackdropURL != "" {
		t.Fatal(result, err)
	}
	tv, err := s.provider.search(ctx, s.token(), "series", "", 1)
	if err != nil || len(tv.Items) != 1 || tv.Items[0].Title != "Series" {
		t.Fatal(tv, err)
	}
	member := actor{"member", false}
	owner := actor{"owner", true}
	other := actor{"other", false}
	input := contract.RequestInput{Kind: "movie", TMDBID: 1}
	r, err := s.create(ctx, member, input)
	if err != nil || r.Status != "pending" || r.Media.Title != "Canonical movie" {
		t.Fatal(r, err)
	}
	search, err := s.Search(ctx, "movie", "movie & more", 1)
	if err != nil || search.Items[0].RequestStatus != "pending" {
		t.Fatal(search, err)
	}
	_, err = s.create(ctx, owner, input)
	assertStatus(t, err, 409)
	if s.list(member, 0, 25).Total != 1 || s.list(other, 0, 25).Total != 0 || s.list(owner, 0, 25).Total != 1 {
		t.Fatal("request privacy violation")
	}
	_, err = s.decide(member, r.ID, "approved")
	assertStatus(t, err, 403)
	_, err = s.decide(other, r.ID, "cancelled")
	assertStatus(t, err, 404)
	r, err = s.decide(owner, r.ID, "approved")
	if err != nil || r.Status != "approved" {
		t.Fatal(r, err)
	}
	_, err = s.decide(member, r.ID, "cancelled")
	assertStatus(t, err, 409)
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("state permissions", err)
	}
	reopened, err := Open(path, up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.Settings().Configured || reopened.list(owner, 0, 25).Items[0].Status != "approved" {
		t.Fatal("state lost")
	}
	tvInput := contract.RequestInput{Kind: "series", TMDBID: 1}
	tvRequest, err := reopened.create(ctx, member, tvInput)
	if err != nil {
		t.Fatal(err)
	} // same ID, different namespace
	_, err = reopened.decide(member, tvRequest.ID, "cancelled")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.create(ctx, other, tvInput); err != nil {
		t.Fatal("cancelled request prevented retry", err)
	}
	if _, err = reopened.configure(ctx, ""); err != nil || reopened.Settings().Configured || reopened.list(owner, 0, 25).Total != 3 {
		t.Fatal("disconnect removed requests", err)
	}
}
func TestConcurrencyAndInternalAuthorization(t *testing.T) {
	up := fixture(t)
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.configure(context.Background(), "test-secret"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			_, err := s.create(context.Background(), actor{"user", false}, contract.RequestInput{Kind: "movie", TMDBID: 1})
			if err != nil {
				if v, ok := err.(serviceError); !ok || v.status != 409 {
					t.Errorf("unexpected error: %v", err)
				}
			}
		})
	}
	wg.Wait()
	if s.list(actor{"admin", true}, 0, 25).Total != 1 {
		t.Fatal("duplicate requests")
	}
	secret := "service-token-at-least-32-characters"
	h := s.Handler(secret)
	for _, test := range []struct {
		method, path, body, auth, subject, admin string
		status                                   int
	}{
		{"GET", "/v1/requests", "", "", "admin", "true", 401},
		{"GET", "/v1/requests", "", "Bearer " + secret, "", "true", 401},
		{"PUT", "/v1/settings", `{"token":"foo"}`, "Bearer " + secret, "user", "false", 403},
		{"POST", "/v1/requests", `{"kind":"movie","tmdbId":1,"requestedBy":"someone"}`, "Bearer " + secret, "user", "false", 400},
		{"GET", "/v1/requests?offset=-1", "", "Bearer " + secret, "user", "false", 400},
		{"GET", "/v1/requests", "", "Bearer " + secret, "user", "false", 200},
	} {
		r := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
		r.Header.Set("Authorization", test.auth)
		r.Header.Set("X-Cask-Subject", test.subject)
		r.Header.Set("X-Cask-Admin", test.admin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != test.status {
			t.Errorf("%s %s: %d != %d: %s", test.method, test.path, w.Code, test.status, w.Body.String())
		}
	}
}
func TestProviderRedirectAndFailedWrite(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect was followed") }))
	defer target.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 307) }))
	defer up.Close()
	s, err := Open("", up.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.configure(context.Background(), "test-secret")
	assertStatus(t, err, 503)
	p := fixture(t)
	defer p.Close()
	s, err = Open("", p.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "file")
	if err = os.WriteFile(path, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	s.path = filepath.Join(path, "state.json")
	_, err = s.configure(context.Background(), "test-secret")
	assertStatus(t, err, 503)
	if s.Settings().Configured {
		t.Fatal("failed write changed memory")
	}
}

func TestEnvironmentManagedTMDB(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetEnvironmentToken("bad token"); err == nil {
		t.Fatal("invalid deployment token accepted")
	}
	if err = s.SetEnvironmentToken("fixture-env-token"); err != nil {
		t.Fatal(err)
	}
	settings := s.Settings()
	if !settings.Configured || !settings.ManagedByEnvironment || s.token() != "fixture-env-token" {
		t.Fatal("deployment credential not active")
	}
	if _, err = s.configure(context.Background(), "replacement"); err == nil {
		t.Fatal("deployment credential editable")
	}
	if _, err = s.configure(context.Background(), ""); err == nil {
		t.Fatal("deployment credential removable")
	}
	data, _ := json.Marshal(settings)
	if strings.Contains(string(data), "fixture-env-token") {
		t.Fatal("credential leaked")
	}
}
