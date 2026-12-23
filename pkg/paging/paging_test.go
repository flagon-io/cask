package paging

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestBidirectionalKeysets(t *testing.T) {
	for _, desc := range []bool{false, true} {
		keys := []string{"a", "b", "c", "d", "e"}
		if desc {
			slices.Reverse(keys)
		}
		page := func(rows []string, token string) ([]string, string, string) {
			t.Helper()
			w := httptest.NewRecorder()
			q := "/items?limit=2&genre=Drama"
			if token != "" {
				q += "&cursor=" + token
			}
			r := httptest.NewRequest("GET", q, nil)
			p, err := New(w, r, "secret", "viewer")
			if err != nil {
				t.Fatal(err)
			}
			start, end := p.Window(len(rows), 0, 2, desc, func(i int) Key { return Key{Name: "same", ID: rows[i]} })
			return rows[start:end], w.Header().Get("X-Cask-Next"), w.Header().Get("X-Cask-Prev")
		}
		a, next, prev := page(keys, "")
		if prev != "" || next == "" || !slices.Equal(a, keys[:2]) {
			t.Fatal("first boundary")
		}
		// Insert an item before the cursor and delete the boundary itself.
		first := "0"
		if desc {
			first = "z"
		}
		changed := append([]string{first, keys[0]}, keys[2:]...)
		b, next, prev := page(changed, next)
		if !slices.Equal(b, keys[2:4]) || next == "" || prev == "" {
			t.Fatal("skipped or repeated a row", b)
		}
		back, _, before := page(changed, prev)
		if !slices.Equal(back, changed[:2]) || before != "" {
			t.Fatal("backwards", back)
		}
		c, next, prev := page(changed, next)
		if !slices.Equal(c, keys[4:]) || next != "" || prev == "" {
			t.Fatal("last page", c)
		}
	}
}

func TestRejectWrongScopeOrExpired(t *testing.T) {
	w := httptest.NewRecorder()
	const base = "/items?limit=2&genre=Drama"
	p, _ := New(w, httptest.NewRequest("GET", base, nil), "secret", "viewer")
	token := p.encode(Key{ID: "id"}, false)
	b, _ := json.Marshal(cursor{Key: Key{ID: "id"}, Expires: 1})
	expired := base64.RawURLEncoding.EncodeToString(append(b, p.sign(b)...))
	for _, tc := range [][3]string{
		{base, "other", token}, {"/items?limit=2", "viewer", token}, {"/other?limit=2&genre=Drama", "viewer", token},
		{base + "&offset=1", "viewer", token}, {base, "viewer", "bad"}, {base, "viewer", expired}, {base, "viewer", token + "x"},
	} {
		r := httptest.NewRequest("GET", tc[0]+"&cursor="+tc[2], nil)
		if _, err := New(w, r, "secret", tc[1]); err != ErrCursor {
			t.Fatal("invalid cursor accepted")
		}
	}
	w.Header().Set("X-Cask-Next", token)
	link := Links("/api/items", url.Values{"genre": {"Sci-Fi & Fantasy"}, "limit": {"2"}, "offset": {"1"}}, w.Header())
	if !strings.Contains(link, "genre=Sci-Fi+%26+Fantasy&limit=2") || strings.Contains(link, "offset") || !strings.HasSuffix(link, `>; rel="next"`) {
		t.Fatal(link)
	}
}
