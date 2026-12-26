package adapter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSABPausedQueue(t *testing.T) {
	for _, status := range []string{"Downloading", "Queued", "Paused", "Extracting", "Failed"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"queue":{"paused":%t,"slots":[{"nzo_id":"job-1","status":%q,"percentage":"15"}]}}`, status != "Paused", status)
		}))
		reg, _ := NewRegistry(Builtins()...)
		raw, _, _ := reg.Get("sabnzbd")
		got := raw.(*sabAdapter).CompletedFile(t.Context(), Connection{URL: server.URL, AllowSubmissions: true}, "job-1")
		server.Close()
		if got.Paused != (status != "Extracting" && status != "Failed") || got.ActiveProgress != nil || (got.Status == "failed") != (status == "Failed") {
			t.Fatal(status, got)
		}
	}
}

func TestNZBOriginAndSubmission(t *testing.T) {
	for _, raw := range []string{"//elsewhere.test/path", "http://feed.test/api", "https://user@feed.test/api", "https://feed.test:9001/api", "file:///tmp/a", ""} {
		if downloadURL(Connection{URL: "https://feed.test/api"}, raw) != "" {
			t.Fatal("unsafe origin", raw)
		}
	}
	var reads, writes int
	var duplicate, ambiguous bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apikey") != "test" {
			t.Error("wrong credential")
		}
		switch q.Get("mode") {
		case "queue", "history":
			reads++
			slots := "[]"
			if duplicate && q.Get("mode") == "history" {
				slots = `[{"nzo_id":"old"}]`
			}
			if q.Get("nzo_ids") != "" && q.Get("mode") == "history" {
				slots = `[{"nzo_id":"job-1","status":"Completed","storage":"/data/complete/Movie"}]`
			}
			fmt.Fprintf(w, `{"%s":{"slots":%s}}`, q.Get("mode"), slots)
		case "addfile":
			writes++
			if r.Method != "POST" || q.Get("nzbname") != "Test.2026.WEB" {
				t.Error("unexpected submission")
			}
			f, _, err := r.FormFile("nzbfile")
			if err != nil {
				t.Error(err)
				return
			}
			f.Close()
			if ambiguous {
				fmt.Fprint(w, `{"status":true,"nzo_ids":["a","b"]}`)
				return
			}
			fmt.Fprint(w, `{"status":true,"nzo_ids":["job-1"]}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer server.Close()
	reg, _ := NewRegistry(Builtins()...)
	raw, _, _ := reg.Get("sabnzbd")
	client := raw.(*sabAdapter)
	c := Connection{URL: server.URL, Secret: "test"}
	payload := `<nzb><file><segments><segment>test@example.test</segment></segments></file></nzb>`
	submit := func(body, want string) {
		got := client.SubmitNZB(t.Context(), c, "Test.2026.WEB", []byte(body))
		if got.Status != want || strings.Contains(got.Message, "example.test") {
			t.Fatal(got)
		}
	}
	submit(payload, "blocked")
	c.AllowSubmissions = true
	for _, bad := range []string{"<html/>", "<nzb/>", payload + "<bad/>", strings.ReplaceAll(payload, "test@example.test", "")} {
		submit(bad, "blocked")
	}
	if reads != 0 || writes != 0 {
		t.Fatal("invalid payload or missing permission reached SABnzbd")
	}
	duplicate = true
	submit(payload, "blocked")
	if writes != 0 {
		t.Fatal("duplicate submission")
	}
	duplicate = false
	ambiguous = true
	submit(payload, "needs_review")
	ambiguous = false
	submit(payload, "submitted")
	if writes != 2 {
		t.Fatal(writes)
	}
	if got := client.CompletedFile(t.Context(), c, "job-1"); !got.Usenet || got.Status != "ready" || got.Path != "Movie" {
		t.Fatal(got)
	}
	if got := client.CompletedFile(t.Context(), c, "job-2"); got.Status != "unavailable" {
		t.Fatal("accepted unrelated job")
	}
}
