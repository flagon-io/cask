package adapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

const qbTestHash = "1234567890abcdef1234567890abcdef12345678"

func testQbit(t *testing.T, h http.HandlerFunc) (*qbitAdapter, Connection) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	reg, err := NewRegistry(Builtins()...)
	if err != nil {
		t.Fatal(err)
	}
	driver, _, _ := reg.Get("qbittorrent")
	return driver.(*qbitAdapter), Connection{ID: "qa", URL: srv.URL + "/web", Secret: "qbt_1234567890123456789012345678", AllowSubmissions: true, Revision: 1}
}

func TestQbitSubmission(t *testing.T) {
	const found = `[{"hash":"` + qbTestHash + `"}]`
	const other = `[{"hash":"wrong"}]`
	const success = `{"added_torrent_ids":["` + qbTestHash + `"],"success_count":1,"failure_count":0,"pending_count":0}`
	const pending = `{"added_torrent_ids":[],"success_count":0,"failure_count":0,"pending_count":1}`
	for _, tc := range []struct {
		name, before       string
		status             int
		reply, after, want string
	}{
		{"legacy", "[]", 200, "Ok.", found, "submitted"},
		{"modern", "[]", 200, success, found, "submitted"},
		{"async", "[]", 202, pending, found, "submitted"},
		{"duplicate", found, 0, "", "", "blocked"},
		{"null", "null", 0, "", "", "blocked"},
		{"wrong filter", other, 0, "", "", "blocked"},
		{"bad acknowledgement", "[]", 200, "{}", found, "needs_review"},
		{"wrong result", "[]", 200, success, other, "needs_review"},
		{"expired", "[]", 403, "", "", "needs_review"},
		{"error", "[]", 500, "", "", "needs_review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer qbt_1234567890123456789012345678" {
					t.Error("missing API key")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /web/api/v2/torrents/info":
					if r.URL.Query().Get("hashes") != qbTestHash {
						t.Error("unfiltered request")
					}
					if writes.Load() == 0 {
						fmt.Fprint(w, tc.before)
					} else {
						fmt.Fprint(w, tc.after)
					}
				case "POST /web/api/v2/torrents/add":
					writes.Add(1)
					if tc.status == 0 {
						t.Error("unexpected submission")
						w.WriteHeader(500)
						return
					}
					if r.ParseMultipartForm(4096) != nil || len(r.MultipartForm.File) != 0 || len(r.MultipartForm.Value) != 1 || len(r.MultipartForm.Value["urls"]) != 1 || r.FormValue("urls") != "magnet:?xt=urn:btih:"+qbTestHash {
						t.Error("unexpected add payload")
					}
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.reply)
				default:
					t.Error("unexpected request")
					w.WriteHeader(404)
				}
			})
			result := q.SubmitMagnet(t.Context(), c, qbTestHash)
			if result.Status != tc.want || (result.Hash == qbTestHash) != (tc.want == "submitted") {
				t.Fatal(result)
			}
			if (tc.status == 0 && writes.Load() != 0) || (tc.status != 0 && writes.Load() != 1) {
				t.Fatalf("writes %d", writes.Load())
			}
		})
	}
}

func TestQbitLoginRefreshesReadsOnly(t *testing.T) {
	for _, cookie := range []string{"SID", "QBT_SID_15815"} {
		t.Run(cookie, func(t *testing.T) {
			var logins, writes atomic.Int32
			q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/web/api/v2/auth/login" {
					if r.FormValue("username") != "test" || r.FormValue("password") != "password" {
						t.Error("missing login")
					}
					http.SetCookie(w, &http.Cookie{Name: cookie, Value: fmt.Sprint(logins.Add(1))})
					if cookie == "SID" {
						fmt.Fprint(w, "Ok.")
					} else {
						w.WriteHeader(204)
					}
					return
				}
				session, err := r.Cookie(cookie)
				if err != nil {
					t.Error("missing cookie")
					w.WriteHeader(403)
					return
				}
				if r.Method == "POST" {
					writes.Add(1)
					w.WriteHeader(403)
					return
				}
				if session.Value == "1" {
					w.WriteHeader(403)
					return
				}
				fmt.Fprint(w, "[]")
			})
			c.Username, c.Secret = "test", "password"
			result := q.SubmitMagnet(t.Context(), c, qbTestHash)
			if result.Status != "needs_review" || logins.Load() != 2 || writes.Load() != 1 {
				t.Fatalf("%s, %d logins, %d writes", result.Status, logins.Load(), writes.Load())
			}
		})
	}
}

func TestQbitCompletedFile(t *testing.T) {
	const video = `{"name":"nested/Film.mkv","size":100,"progress":1,"priority":1}`
	for _, tc := range []struct{ name, state, dir, files, want string }{
		{"ready", "stalledUP", "/completed", video, "ready"},
		{"stopped", "stoppedUP", "/completed/", video, "ready"},
		{"paused", "pausedDL", "/completed", "", "waiting"},
		{"paused", "stoppedDL", "/completed", "", "waiting"},
		{"failed", "missingFiles", "/completed", "", "failed"},
		{"checking", "checkingUP", "/completed", "", "waiting"},
		{"traversal", "uploading", "/a/../completed", "", "unavailable"},
		{"multiple", "uploading", "/completed", video + "," + video, "ambiguous"},
		{"escape", "uploading", "/completed", `{"name":"../Film.mkv","size":1,"progress":1,"priority":1}`, "ambiguous"},
		{"partial", "uploading", "/completed", `{"name":"Film.mkv","size":1,"progress":0.8,"priority":1}`, "ambiguous"},
		{"skipped", "uploading", "/completed", `{"name":"Film.mkv","size":1,"progress":1,"priority":0}`, "ambiguous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/web/api/v2/torrents/info":
					fmt.Fprintf(w, `[{"hash":%q,"state":%q,"save_path":%q,"amount_left":0,"progress":1}]`, qbTestHash, tc.state, tc.dir)
				case "/web/api/v2/torrents/files":
					if r.URL.Query().Get("hash") != qbTestHash || tc.files == "" {
						t.Error("unexpected file lookup")
					}
					fmt.Fprintf(w, "[%s]", tc.files)
				default:
					t.Error("unexpected request")
					w.WriteHeader(404)
				}
			})
			got := q.CompletedFile(t.Context(), c, qbTestHash)
			if got.Paused != (tc.name == "paused") {
				t.Fatal("incorrect pause state", got)
			}
			if got.Status != tc.want || got.Status == "ready" && (got.Directory != tc.dir || got.Path != "nested/Film.mkv" || got.Size != 100) {
				t.Fatal(got)
			}
		})
	}
}

func TestQbitOptInAndHashRequired(t *testing.T) {
	q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected upstream call") })
	for _, h := range []string{qbTestHash, qbTestHash + "&tr=anything", ""} {
		c.AllowSubmissions = h != qbTestHash
		if q.SubmitMagnet(t.Context(), c, h).Status != "blocked" || q.CompletedFile(t.Context(), c, h).Status != "unavailable" {
			t.Fatal("missing guard")
		}
	}
}

func TestCompletedPackEpisode(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"2x02", "ready"}, {"2x02-03", "ambiguous"}, {"S02E02", "ready"}, {"S02E01", "ambiguous"}, {"S02E02E03", "ambiguous"}, {"S01E02", "ambiguous"},
	} {
		q, c := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/web/api/v2/torrents/info" {
				fmt.Fprintf(w, `[{"hash":%q,"state":"uploading","save_path":"/data","amount_left":0,"progress":1}]`, qbTestHash)
			} else {
				fmt.Fprintf(w, `[{"name":"show.S02E01.mkv","size":10,"progress":1,"priority":1},{"name":"show.%s.mkv","size":11,"progress":1,"priority":1}]`, tc.name)
			}
		})
		ep := 2
		if tc.name == "S02E01" {
			ep = 1
		}
		got := q.CompletedEpisode(t.Context(), c, qbTestHash, medianame.PackEpisode{Season: 2, Episode: ep})
		if got.Status != tc.want || tc.want == "ready" && got.Size != 11 {
			t.Fatal(tc, got)
		}
		if q.CompletedFile(t.Context(), c, qbTestHash).Status != "ambiguous" {
			t.Fatal("ordinary imports must reject packs")
		}
	}
}
