package adapter

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
)

type delugeFolderCase struct{ name, dest, config, key string }

const fixtureTVFolder = "/data/torrents/tv"

func TestDelugeFolderRouting(t *testing.T) {
	const dir = fixtureTVFolder
	for _, tc := range []delugeFolderCase{
		{"default", "", "", ""},
		{"direct", dir, `{"move_completed":false}`, "download_location"},
		{"staged", dir, `{"move_completed":true}`, "move_completed_path"},
		{"missing setting", dir, "{}", ""},
		{"unsafe", "/data/../config", "", ""},
	} {
		t.Run(tc.name, tc.run)
	}
}

func (tc delugeFolderCase) run(t *testing.T) {
	var writes, reads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			Method string
			Params []json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("invalid rpc")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			w.Header().Set("Set-Cookie", "_session_id=fixture")
		case "web.connected":
		case "core.get_config_values":
			reads.Add(1)
			if len(rpc.Params) != 1 || string(rpc.Params[0]) != `["move_completed"]` {
				t.Error("requested unrelated settings")
			}
			result = json.RawMessage(tc.config)
		case "core.get_session_state":
			result = []string{}
		case "core.add_torrent_magnet":
			writes.Add(1)
			expected := map[string]string{}
			if tc.key != "" {
				expected[tc.key] = fixtureTVFolder
			}
			var got map[string]string
			if len(rpc.Params) != 2 || json.Unmarshal(rpc.Params[1], &got) != nil || !reflect.DeepEqual(expected, got) {
				t.Errorf("options %v", got)
			}
			result = qbTestHash
		default:
			t.Errorf("unexpected rpc %q", rpc.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer srv.Close()
	registry, _ := NewRegistry(Builtins()...)
	d, _, _ := registry.Get("deluge")
	result := d.(FolderClient).SubmitMagnetTo(t.Context(), Connection{Secret: "fixture", URL: srv.URL}, qbTestHash, tc.dest)
	if (tc.config != "") != (reads.Load() == 1) {
		t.Fatal("unexpected config lookup")
	}
	if tc.dest != "" && tc.key == "" {
		if result.Status != "blocked" || writes.Load() != 0 {
			t.Fatal("invalid route submitted")
		}
	} else if result.Status != "submitted" || writes.Load() != 1 {
		t.Fatal("missing submission")
	}
}
