package adapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

func TestAbsolutePackReaders(t *testing.T) {
	for _, tc := range []struct {
		name, other string
		edition     bool
		ready       bool
	}{
		{"exact", "Show - 013.mkv", false, true},
		{"duplicate", "Show - 014v2.mkv", false, false},
		{"canonical sibling", "Show.S02E02.mkv", false, true},
		{"movie cut", "Film.2020.Theatrical.mkv", true, true},
		{"duplicate cut", "Film.2020.Extended.1080p.mkv", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			picked := "Show - 014.mkv"
			if tc.edition {
				picked = "Film.2020.Extended.mkv"
			}
			tr, trConn := testTransmission(t, func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":{"torrents":[{"hash_string":%q,"download_dir":"/downloads","metadata_percent_complete":1,"error":0,"status":6,"left_until_done":0,"percent_done":1,"files":[{"name":%q,"length":12},{"name":%q,"length":11}],"file_stats":[{"wanted":true,"bytes_completed":12},{"wanted":true,"bytes_completed":11}]}]}}`, trHash, tc.other, picked)
			})
			qb, qbConn := testQbit(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/web/api/v2/torrents/info" {
					fmt.Fprintf(w, `[{"hash":%q,"state":"uploading","save_path":"/data","amount_left":0,"progress":1}]`, qbTestHash)
				} else {
					fmt.Fprintf(w, `[{"name":%q,"size":12,"progress":1,"priority":1},{"name":%q,"size":11,"progress":1,"priority":1}]`, tc.other, picked)
				}
			})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Method string }
				if json.NewDecoder(r.Body).Decode(&req) != nil {
					t.Error("rpc")
					return
				}
				switch req.Method {
				case "auth.login":
					w.Header().Set("Set-Cookie", "_session_id=fixture")
				case "web.connected":
				case "core.get_torrent_status":
					fmt.Fprintf(w, `{"id":1,"result":{"state":"Seeding","is_finished":true,"progress":100,"save_path":"/data","files":[{"path":%q,"index":0,"size":12},{"path":%q,"index":1,"size":11}],"file_progress":[1,1]}}`, tc.other, picked)
					return
				default:
					t.Error(req.Method)
				}
				fmt.Fprint(w, `{"id":1,"result":true}`)
			}))
			defer srv.Close()
			registry, _ := NewRegistry(Builtins()...)
			d, _, _ := registry.Get("deluge")
			for _, client := range []struct {
				driver PackReader
				conn   Connection
				hash   string
			}{
				{tr, trConn, trHash}, {qb, qbConn, qbTestHash}, {d.(PackReader), Connection{Secret: "fixture", URL: srv.URL}, qbTestHash},
			} {
				for _, num := range []int{14, 15} {
					target := medianame.VideoTarget{Season: 2, Episode: num - 12, Absolute: num}
					if tc.edition {
						target = medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2020", MovieEdition: "extended"}
						if num == 15 {
							target.MovieEdition = "unrated"
						}
					}
					got := client.driver.CompletedEpisode(t.Context(), client.conn, client.hash, target)
					if tc.ready && num == 14 {
						if got.Status != "ready" || got.Path != picked || got.Size != 11 {
							t.Errorf("%T wrong file %+v", client.driver, got)
						}
					} else if got.Status != "ambiguous" {
						t.Errorf("%T selected duplicate or missing file %+v", client.driver, got)
					}
				}
			}
		})
	}
}
