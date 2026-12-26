package adapter

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFeedFormats(t *testing.T) {
	for _, raw := range []string{
		`<rss><channel/></rss>`,
		`<?xml version="1.0"?><rss><channel/></rss>`,
		`<html><body><div id="webkit-xml-viewer-source-xml"><rss xmlns=""><channel><item><title>One &amp; Two</title></item></channel></rss></div><div>viewer</div></body></html>`,
		`<html><body><pre style="white-space: pre-wrap">&lt;rss&gt;&lt;channel/&gt;&lt;/rss&gt;</pre></body></html>`,
	} {
		b, err := feedXML(raw)
		var out xmlRSS
		if err != nil || parseXML(b, &out) != nil || out.Channel == nil {
			t.Fatal(raw, err)
		}
	}
}

func TestUnavailableProxyIsNotAnEmptyResult(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct {
			URL string `json:"url"`
		}
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("unexpected call")
			w.WriteHeader(400)
			return
		}
		const feed = `<rss><channel/></rss>`
		switch r.URL.Path {
		case "/redirect/v1":
			http.Redirect(w, r, "/wrong", 302)
			return
		case "/error/v1":
			fmt.Fprint(w, `{"status":"error","message":"private-info"}`)
			return
		case "/invalid/v1":
			fmt.Fprint(w, "private-info")
			return
		case "/wrong/v1":
			in.URL = "https://different.invalid/private-info"
		case "/mismatch/v1":
			in.URL += "&changed=true"
		case "/denied/v1":
			fmt.Fprintf(w, `{"status":"ok","solution":{"url":%q,"status":403,"response":%q}}`, in.URL, feed)
			return
		case "/html/v1":
			fmt.Fprintf(w, `{"status":"ok","solution":{"url":%q,"status":200,"response":"<html>private-info</html>"}}`, in.URL)
			return
		default:
			t.Error("unexpected path")
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "solution": map[string]any{"url": in.URL, "status": 200, "response": feed}})
	}))
	defer srv.Close()
	d := Builtins()[0].(Searcher)
	tests := []string{"error", "invalid", "wrong", "mismatch", "denied", "html", "redirect"}
	for _, mode := range tests {
		c := Connection{URL: srv.URL + "/source", Secret: "private-info", FlareSolverrURL: srv.URL + "/" + mode}
		if _, _, err := d.Search(t.Context(), c, "title", nil, 25, 0); err == nil || strings.Contains(err.Error(), "private-info") {
			t.Fatal(mode, err)
		}
	}
	if int(calls.Load()) != len(tests) {
		t.Fatal("unexpected fallback or redirect")
	}
}
