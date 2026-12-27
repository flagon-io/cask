package adapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

const trHash = "0123456789abcdef0123456789abcdef01234567"

func testTransmission(t *testing.T, h http.HandlerFunc) (*transmissionAdapter, Connection) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	reg, err := NewRegistry(Builtins()...)
	if err != nil {
		t.Fatal(err)
	}
	d, _, _ := reg.Get("transmission")
	return d.(*transmissionAdapter), Connection{URL: srv.URL + "/rpc", AllowSubmissions: true, Username: "fixture", Secret: "password"}
}

func TestTransmissionGrant(t *testing.T) {
	d, c := testTransmission(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected RPC") })
	if d.SubmitMagnetTo(t.Context(), c, trHash, "/unsafe/../data").Status != "blocked" || d.SubmitMagnet(t.Context(), c, trHash+"&tr=private").Status != "blocked" {
		t.Fatal("bad submission accepted")
	}
	c.AllowSubmissions = false
	if d.SubmitMagnet(t.Context(), c, trHash).Status != "blocked" || d.CompletedFile(t.Context(), c, trHash).Status != "unavailable" {
		t.Fatal("missing grant")
	}
}

func TestTransmissionSubmit(t *testing.T) {
	for _, tc := range []struct {
		mode, want string
		adds       int32
	}{
		{"modern", "submitted", 1}, {"legacy", "submitted", 1}, {"exists", "blocked", 0}, {"race", "blocked", 1}, {"wrong", "blocked", 0}, {"null", "blocked", 0}, {"expired", "needs_review", 1}, {"uncertain", "needs_review", 1}, {"missing", "needs_review", 1}, {"wrong-ack", "needs_review", 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			var adds atomic.Int32
			d, c := testTransmission(t, func(w http.ResponseWriter, r *http.Request) {
				user, pw, ok := r.BasicAuth()
				if !ok || user != "fixture" || pw != "password" || r.URL.Path != "/rpc" || r.Method != "POST" {
					t.Error("wrong endpoint or credentials")
				}
				if r.Header.Get("X-Transmission-Session-Id") != "session" {
					w.Header().Set("X-Transmission-Session-Id", "session")
					w.WriteHeader(409)
					return
				}
				var req struct {
					Method            string
					Params, Arguments map[string]any
				}
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("invalid request")
					return
				}
				args := req.Params
				read, write, folder, added, hashKey := "torrent_get", "torrent_add", "download_dir", "torrent_added", "hash_string"
				if tc.mode == "legacy" {
					if req.Method == "torrent_get" {
						fmt.Fprint(w, `{"result":"method name not recognized"}`)
						return
					}
					args = req.Arguments
					read, write, folder, added, hashKey = "torrent-get", "torrent-add", "download-dir", "torrent-added", "hashString"
				}
				out := map[string]any{}
				switch req.Method {
				case read:
					if fmt.Sprint(args["ids"]) != "["+trHash+"]" {
						t.Error("not filtered by hash")
					}
					torrents := []any{}
					if tc.mode == "exists" || adds.Load() > 0 && tc.mode != "missing" {
						torrents = append(torrents, map[string]string{hashKey: trHash})
					}
					if tc.mode == "wrong" {
						torrents = append(torrents, map[string]string{hashKey: "different"})
					}
					if tc.mode == "null" {
						torrents = nil
					}
					out["torrents"] = torrents
				case write:
					adds.Add(1)
					if len(args) != 2 || args[folder] != "/data/tv" || args["filename"] != "magnet:?xt=urn:btih:"+trHash {
						t.Error("unsafe arguments")
					}
					h := trHash
					switch tc.mode {
					case "race":
						added = "torrent_duplicate"
					case "wrong-ack":
						h = "different"
					case "expired":
						w.Header().Set("X-Transmission-Session-Id", "new")
						w.WriteHeader(409)
						return
					case "uncertain":
						w.WriteHeader(500)
						return
					}
					out[added] = map[string]string{hashKey: h}
				default:
					t.Errorf("unexpected method %s", req.Method)
					return
				}
				if tc.mode == "legacy" {
					json.NewEncoder(w).Encode(map[string]any{"result": "success", "arguments": out})
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "result": out, "id": 1})
			})
			got := d.SubmitMagnetTo(t.Context(), c, trHash, "/data/tv")
			if got.Status != tc.want || adds.Load() != tc.adds || (got.Hash == trHash) != (tc.want == "submitted") {
				t.Fatal(got, adds.Load())
			}
		})
	}
}

func TestTransmissionCompletion(t *testing.T) {
	const base = `{"hash_string":"` + trHash + `","download_dir":"/downloads","metadata_percent_complete":1,"error":0,"status":6,"left_until_done":0,"percent_done":1,"files":[{"name":"Show/S01E01.mkv","length":12},{"name":"Show/S01E02.mkv","length":11}],"file_stats":[{"wanted":true,"bytes_completed":12},{"wanted":true,"bytes_completed":11}]}`
	for _, tc := range []struct{ name, from, to, want string }{
		{"paused", `"status":6,"left_until_done":0,"percent_done":1`, `"status":0,"left_until_done":1,"percent_done":0.95`, "waiting"},
		{"stopped complete", `"status":6`, `"status":0`, "ready"},
		{"ready", "", "", "ready"}, {"skipped", `"wanted":true,"bytes_completed":11`, `"wanted":false,"bytes_completed":11`, "ambiguous"}, {"partial", `"bytes_completed":11`, `"bytes_completed":8`, "ambiguous"}, {"duplicate", "E01", "E02", "ambiguous"}, {"escape", "Show/", "../", "ambiguous"}, {"absolute", "Show/", "/data/", "ambiguous"}, {"missing", "E02", "E04", "ambiguous"}, {"wrong hash", trHash, "wrong", "unavailable"}, {"checking", `"status":6`, `"status":2`, "waiting"}, {"tracker", `"error":0`, `"error":1`, "ready"}, {"local", `"error":0`, `"error":3`, "failed"}, {"no metadata", `"metadata_percent_complete":1`, `"metadata_percent_complete":0`, "waiting"}, {"missing field", `"file_stats"`, `"unknown"`, "unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, c := testTransmission(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"torrents":[%s]}}`, strings.Replace(base, tc.from, tc.to, 1))
			})
			got := d.CompletedEpisode(t.Context(), c, trHash, medianame.PackEpisode{Season: 1, Episode: 2})
			if got.Paused != (tc.name == "paused") {
				t.Fatal("incorrect pause state", got)
			}
			if got.Status != tc.want || got.Status == "ready" && (got.Directory != "/downloads" || got.Path != "Show/S01E02.mkv" || got.Size != 11) {
				t.Fatal(got)
			}
			if tc.name == "ready" && d.CompletedFile(t.Context(), c, trHash).Status != "ambiguous" {
				t.Fatal("pack treated as a single movie")
			}
		})
	}
}
