package acquisition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestDetectDraftCategories(t *testing.T) {
	var calls atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("t") != "caps" || q.Get("apikey") != "private-token" {
			t.Error("not an authenticated capabilities probe")
		}
		if fail.Load() {
			http.Error(w, "private-token", 503)
			return
		}
		fmt.Fprint(w, `<caps><categories><category id="423" name=" Films "/><category id="627" name="TV   shows"/><category id="999" name="private-token"><subcat id="5000" name="TV"/></category></categories></caps>`)
	}))
	defer srv.Close()
	key := strings.Repeat("k", 40)
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler(key)
	in := contract.CategoryProbe{Kind: "torznab", Secret: "private-token", URL: srv.URL}
	probe := func(token, admin string) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/v1/categories/detect", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Cask-Admin", admin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if strings.Contains(w.Body.String(), "private-token") {
			t.Fatal("echoed secret")
		}
		return w
	}
	if probe("bad", "true").Code == 200 || probe(key, "false").Code != 403 {
		t.Fatal("missing access controls")
	}
	in.Kind = "deluge"
	if probe(key, "true").Code != 400 {
		t.Fatal("accepted client")
	}
	in.Kind = "newznab"
	in.URL = srv.URL + "?api=wrong"
	if probe(key, "true").Code != 400 || calls.Load() != 0 {
		t.Fatal("invalid source contacted")
	}
	in.URL = srv.URL
	for _, kind := range []string{"torznab", "newznab"} {
		in.Kind = kind
		w := probe(key, "true")
		var got contract.CategoryMapping
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Movie != 423 || got.Series != 627 {
			t.Fatal(w.Code, got)
		}
	}
	fail.Store(true)
	if probe(key, "true").Code != 503 || calls.Load() != 3 || len(s.Connections().Items) != 0 || s.generation != 0 {
		t.Fatal("draft mutated the connection list or retried")
	}
}
