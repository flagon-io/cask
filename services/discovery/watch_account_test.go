package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestAccountWatchlist(t *testing.T) {
	var phase, approvals, reads atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "secret") {
			t.Error("credential in query")
		}
		if strings.HasPrefix(r.URL.Path, "/4/auth/") {
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer app-secret" {
				t.Error("wrong app identity")
			}
			if r.URL.Path == "/4/auth/request_token" {
				approvals.Add(1)
				fmt.Fprint(w, `{"success":true,"request_token":"challenge"}`)
				return
			}
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["request_token"] != "challenge" {
				t.Error("wrong challenge")
			}
			fmt.Fprint(w, `{"success":true,"account_id":"private-id","access_token":"user-secret"}`)
			return
		}
		reads.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer user-secret" || r.URL.Query().Get("sort_by") != "created_at.desc" {
			t.Error("unexpected account operation")
		}
		switch r.URL.Path {
		case "/4/account/private-id/movie/watchlist":
			if phase.Load() == 4 {
				close(entered)
				<-release
			}
			if phase.Load() > 0 {
				fmt.Fprint(w, `{"page":1,"total_results":1,"total_pages":1,"results":[{"id":6,"title":"New"}]}`)
				return
			}
			if r.URL.Query().Get("page") == "1" {
				fmt.Fprint(w, `{"page":1,"total_results":3,"total_pages":2,"results":[{"id":1,"title":"Film"},{"id":8,"title":"Excluded","adult":true}]}`)
				return
			}
			fmt.Fprint(w, `{"page":2,"total_results":3,"total_pages":2,"results":[{"id":2,"title":"Next"}]}`)
		case "/4/account/private-id/tv/watchlist":
			if phase.Load() == 1 {
				http.Error(w, "user-secret", 429)
				return
			}
			if phase.Load() == 2 {
				fmt.Fprint(w, `{"page":1,"total_results":3,"total_pages":1,"results":[]}`)
				return
			}
			fmt.Fprint(w, `{"page":1,"total_results":1,"total_pages":1,"results":[{"id":1,"name":"Series"}]}`)
		default:
			t.Error("unknown operation")
		}
	}))
	defer up.Close()
	ctx := t.Context()
	db := filepath.Join(t.TempDir(), "discovery.json")
	open := func() *Service {
		s, err := Open(db, up.URL+"/3")
		if err != nil {
			t.Fatal(err)
		}
		s.state.Token = "app-secret"
		return s
	}
	s := open()
	now := time.Now().UTC()
	owner := actor{subject: "member"}
	other := actor{subject: "owner", admin: true}
	s.state.Watchlists = map[string]contract.Watchlist{owner.subject: {Items: []contract.Media{{Kind: "movie", TMDBID: 19, Title: "Local"}}}}
	start, err := s.beginAccount(ctx, owner, now)
	if err != nil || start.ApprovalURL != "https://www.themoviedb.org/auth/access?request_token=challenge" {
		t.Fatal("approval", err)
	}
	retry, err := s.beginAccount(ctx, owner, now)
	if err != nil || start != retry || approvals.Load() != 1 {
		t.Fatal("approval replay")
	}
	link := contract.AccountWatchlistChange{Action: "connect", LinkID: start.LinkID}
	if s.changeAccount(ctx, other, link, now) == nil {
		t.Fatal("approval stolen")
	}
	for range 2 {
		if err := s.changeAccount(ctx, owner, link, now); err != nil {
			t.Fatal(err)
		}
	}
	if reads.Load() != 3 {
		t.Fatal("expected one paged read", reads.Load())
	}
	s = open()
	page := func(a actor) contract.AccountWatchlist {
		out, err := s.accountPage(ctx, a, 0)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out)
		if strings.Contains(string(b), "secret") || strings.Contains(string(b), "private-id") {
			t.Fatal("private data exposed")
		}
		return out
	}
	if page(other).Total != 0 || page(other).LinkID != "" {
		t.Fatal("admin saw a member's shelf")
	}
	if p := page(owner); p.Total != 3 || p.Items[0].Title != "Film" || p.Items[1].Title != "Series" || p.Items[2].Title != "Next" {
		t.Fatal("wrong titles")
	}
	if err := s.syncAccountWatchlist(ctx, now.Add(23*time.Hour)); err != nil || reads.Load() != 3 {
		t.Fatal("early sync", err)
	}
	for i := 1; i <= 3; i++ {
		phase.Store(int32(i))
		if err := s.syncAccountWatchlist(ctx, now.Add(time.Duration(i)*25*time.Hour)); err != nil {
			t.Fatal(err)
		}
		s = open()
		p := page(owner)
		if i < 3 && (p.Total != 3 || p.Problem == "" || p.Items[0].Title != "Film") {
			t.Fatal("partial refresh replaced shelf")
		}
		if i == 3 && (p.Total != 2 || p.Problem != "" || p.Items[0].Title != "New") {
			t.Fatal("additions and removals lost")
		}
	}
	phase.Store(4)
	done := make(chan error, 1)
	go func() { done <- s.syncAccountWatchlist(ctx, now.Add(120*time.Hour)) }()
	<-entered
	link.Action = "disconnect"
	err = s.changeAccount(ctx, owner, link, now)
	close(release)
	if err != nil || <-done != nil {
		t.Fatal("disconnect", err)
	}
	s = open()
	data, _ := os.ReadFile(db)
	if strings.Contains(string(data), "user-secret") || page(owner).LinkID != "" || len(s.state.Watchlists[owner.subject].Items) != 1 || len(s.state.Requests) != 0 {
		t.Fatal("late sync or local data changed")
	}
}

func TestSeriesRequestOpenings(t *testing.T) {
	now := time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC)
	a := actor{subject: "member"}
	st := state{Policy: contract.RequestPolicy{Quota: &contract.RequestQuota{Days: 7, Series: 3}}}
	for _, age := range []int{1, 2, 6, 3} {
		st.Requests = append(st.Requests, contract.Request{Media: contract.Media{Kind: "series"}, RequestedBy: a.subject, CreatedAt: now.AddDate(0, 0, -age).Format(time.RFC3339), Status: "approved"})
	}
	q := memberUsage(&st, a, now)[0]
	if len(q.Openings) != 3 || q.Openings[0] != q.NextSlot || q.Openings[1] != now.AddDate(0, 0, 5).Format(time.RFC3339) || q.Openings[2] != now.AddDate(0, 0, 6).Format(time.RFC3339) {
		t.Fatal(q)
	}
}
