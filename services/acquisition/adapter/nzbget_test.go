package adapter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const nzbgetDocument = "<nzb><file><segments><segment>fixture@test.invalid</segment></segments></file></nzb>"

func nzbgetFixture(t *testing.T, response func(string, []any) string) (*nzbgetAdapter, Connection) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		var req struct {
			Method string
			Params []any
			ID     int
		}
		if !ok || u != "user" || p != "password" || r.Method != "POST" || r.URL.RequestURI() != "/proxy/jsonrpc" || json.NewDecoder(r.Body).Decode(&req) != nil || req.ID != 1 || req.Params == nil {
			t.Error("unexpected NZBGet request")
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `{"id":1,"result":%s}`, response(req.Method, req.Params))
	}))
	t.Cleanup(server.Close)
	registry, err := NewRegistry(Builtins()...)
	if err != nil {
		t.Fatal(err)
	}
	d, _, _ := registry.Get("nzbget")
	return d.(*nzbgetAdapter), Connection{URL: server.URL + "/proxy", Username: "user", Secret: "password", AllowSubmissions: true}
}

func TestNZBGetShutdownDuringSubmission(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	var writes atomic.Int32
	d, c := nzbgetFixture(t, func(method string, params []any) string {
		if method == "append" {
			writes.Add(1)
			stop()
			return "42"
		}
		if method == "listgroups" && writes.Load() > 0 {
			return `[{"NZBID":42,"Kind":"NZB","NZBFilename":"Movie.2026.nzb","NZBName":"Movie.2026","Status":"DOWNLOADING"}]`
		}
		return "[]"
	})
	got := d.SubmitNZB(ctx, c, "Movie 2026", []byte(nzbgetDocument))
	if got.Status != "submitted" || got.Hash == "" || writes.Load() != 1 {
		t.Fatal(got)
	}
	if d.SubmitNZB(ctx, c, "Another movie", []byte(nzbgetDocument)).Status != "blocked" || writes.Load() != 1 {
		t.Fatal("already cancelled submission proceeded")
	}
	early, done := context.WithTimeout(t.Context(), time.Second)
	defer done()
	child, cancel := submissionContext(early)
	defer cancel()
	want, _ := early.Deadline()
	if deadline, ok := child.Deadline(); !ok || deadline.After(want) {
		t.Fatal("extended deadline")
	}
}

func TestNZBGetSubmission(t *testing.T) {
	var writes atomic.Int32
	d, c := nzbgetFixture(t, func(method string, params []any) string {
		switch method {
		case "status":
			return `{"DownloadPaused":false}`
		case "listgroups":
			if writes.Load() > 0 {
				return `[{"NZBID":42,"Kind":"NZB","NZBFilename":"Movie.2026.nzb","NZBName":"Movie.2026","Status":"DOWNLOADING","FileSizeHi":2,"FileSizeLo":0,"RemainingSizeHi":1,"RemainingSizeLo":0}]`
			}
		case "history":
			if len(params) != 1 || params[0] != false {
				t.Error("unexpected history scope")
			}
		case "append":
			writes.Add(1)
			if len(params) != 11 || params[0] != "Movie.2026.nzb" || params[1] != base64.StdEncoding.EncodeToString([]byte(nzbgetDocument)) || params[8] != "SCORE" {
				t.Error("unexpected upload")
			}
			return "42"
		default:
			t.Errorf("unexpected method %s", method)
		}
		return "[]"
	})
	ctx := t.Context()
	submit := func() string { return d.SubmitNZB(ctx, c, "Movie 2026", []byte(nzbgetDocument)).Status }
	c.AllowSubmissions = false
	if submit() != "blocked" {
		t.Fatal("read-only client accepted submission")
	}
	c.AllowSubmissions = true
	if d.SubmitNZB(ctx, c, "Movie 2026", []byte("https://example.invalid")).Status != "blocked" || writes.Load() != 0 {
		t.Fatal("invalid submission")
	}
	res := d.SubmitNZB(ctx, c, "Movie 2026", []byte(nzbgetDocument))
	if res.Status != "submitted" || len(res.Hash) != 64 || submit() != "blocked" || writes.Load() != 1 {
		t.Fatal(res)
	}
	c.URL += "/jsonrpc"
	items, more, err := d.Observe(ctx, c)
	if err != nil || more || len(items) != 1 || items[0].Identity != res.Hash || items[0].Progress == nil || items[0].SizeBytes == nil || *items[0].Progress != 0.5 || *items[0].SizeBytes != 8<<30 {
		t.Fatal(items, err)
	}
	if f := d.CompletedFile(ctx, c, res.Hash); f.Status != "waiting" || f.ActiveProgress == nil || *f.ActiveProgress != 0.5 {
		t.Fatal(f)
	}
	c.AllowSubmissions = false
	if d.CompletedFile(ctx, c, res.Hash).Status != "unavailable" {
		t.Fatal("revoked grant")
	}
}

func TestNZBGetPreflightAndAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name, history, ack, want string
		writes                   int32
	}{
		{"renamed", `[{"NZBID":3,"Name":"Renamed","NZBFilename":"movie.2026.nzb"}]`, "1", "blocked", 0},
		{"bad history", "null", "1", "blocked", 0},
		{"duplicate ids", `[{"NZBID":3,"Name":"A"},{"NZBID":3,"Name":"B"}]`, "1", "blocked", 0},
		{"lost response", "[]", "null", "needs_review", 1},
		{"unconfirmed id", "[]", "8", "needs_review", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			d, c := nzbgetFixture(t, func(method string, _ []any) string {
				switch method {
				case "history":
					return tc.history
				case "append":
					writes.Add(1)
					return tc.ack
				}
				return "[]"
			})
			if r := d.SubmitNZB(t.Context(), c, "Movie 2026", []byte(nzbgetDocument)); r.Status != tc.want || writes.Load() != tc.writes {
				t.Fatal(r, writes.Load())
			}
		})
	}
}

func TestNZBGetUnknownPauseDoesNotCountAsProgress(t *testing.T) {
	job := nzbgetJob{NZBID: 8, NZBFilename: "Show.nzb", Name: "Show", Kind: "NZB", Status: "DOWNLOADING"}
	zero, one := uint32(0), uint32(1)
	job.FileSizeHi, job.FileSizeLo = &zero, &one
	job.RemainingSizeHi, job.RemainingSizeLo = &zero, &one
	data, _ := json.Marshal([]nzbgetJob{job})
	for _, status := range []string{"null", "{}", "false"} {
		d, c := nzbgetFixture(t, func(method string, _ []any) string {
			if method == "listgroups" {
				return string(data)
			}
			return status
		})
		if got := d.CompletedFile(t.Context(), c, job.key()); got.Status != "waiting" || got.Paused || got.ActiveProgress != nil {
			t.Fatal(status, got)
		}
	}
}

func TestNZBGetPausedQueue(t *testing.T) {
	job := nzbgetJob{Category: "Shows", NZBID: 8, NZBFilename: "Show.nzb", Name: "Show", Kind: "NZB"}
	for _, state := range []string{"QUEUED", "PAUSED", "DOWNLOADING", "UNPACKING"} {
		job.Status = state
		data, _ := json.Marshal([]nzbgetJob{job})
		d, c := nzbgetFixture(t, func(method string, _ []any) string {
			switch method {
			case "listgroups":
				return string(data)
			case "status":
				return `{"DownloadPaused":true}`
			default:
				t.Error("unexpected method", method)
				return "null"
			}
		})
		paused := state != "UNPACKING"
		got := d.CompletedFile(t.Context(), c, job.key())
		if got.Status != "waiting" || got.Paused != paused || got.ActiveProgress != nil {
			t.Fatal(state, got)
		}
		items, _, err := d.Observe(t.Context(), c)
		if err != nil || len(items) != 1 || items[0].Category != "Shows" || (items[0].Status == "paused") != paused {
			t.Fatal(state, items, err)
		}
	}
}

func TestNZBGetHistory(t *testing.T) {
	job := nzbgetJob{NZBID: 8, NZBFilename: "Show.nzb", Name: "Renamed", Kind: "NZB", DestDir: "/complete/show"}
	key := job.key()
	for _, tc := range []struct{ status, final, want string }{
		{"SUCCESS/ALL", "/sorted/show/", "ready"}, {"SUCCESS/UNPACK", "", "ready"}, {"SUCCESS/ALL", "/complete/../other", "invalid"}, {"WARNING/HEALTH", "", "ambiguous"}, {"DELETED/MANUAL", "", "ambiguous"}, {"FAILURE/PAR", "", "failed"},
	} {
		t.Run(tc.status+tc.want, func(t *testing.T) {
			j := job
			j.Status, j.FinalDir = tc.status, tc.final
			data, _ := json.Marshal([]nzbgetJob{j})
			d, c := nzbgetFixture(t, func(method string, _ []any) string {
				if method == "history" {
					return string(data)
				}
				return "[]"
			})
			f := d.CompletedFile(t.Context(), c, key)
			if f.Status != tc.want {
				t.Fatal(f)
			}
			if f.Status == "ready" {
				dir := "/complete"
				if tc.final != "" {
					dir = "/sorted"
				}
				if !f.Usenet || f.Directory != dir || f.Path != "show" {
					t.Fatal(f)
				}
			}
			j.NZBFilename = "Other.nzb"
			if d.CompletedFile(t.Context(), c, j.key()).Status != "unavailable" {
				t.Fatal("matched reused id")
			}
		})
	}
}
