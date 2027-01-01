package catalog

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTransferInputRangeAndIsolation(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trap" {
			t.Error("followed a redirect")
			return
		}
		if r.Header.Get("Authorization") != "Bearer service" || r.Header.Get("X-Cask-Subject") != "viewer" ||
			r.Header.Get("Cookie") != "" || r.Header.Get("Range") != "bytes=4-7" {
			t.Error("unexpected range headers")
		}
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/trap", 302)
		case "/wrong":
			w.Header().Set("Content-Type", "video/mp4")
		case "/missing":
			w.WriteHeader(409)
		case "/confirmed":
			w.Header().Set("Content-Type", "video/x-matroska")
			w.Header().Set("Content-Range", "bytes 4-7/100")
			w.Header().Set("Set-Cookie", "private")
			w.WriteHeader(206)
			w.Write([]byte("data"))
		default:
			t.Error("unexpected transfer")
		}
	}))
	defer target.Close()
	for _, tc := range []struct {
		path, interval string
		code           int
	}{
		{"/confirmed", "bytes=4-7", 206},
		{"/redirect", "bytes=4-7", 415},
		{"/wrong", "bytes=4-7", 415},
		{"/missing", "bytes=4-7", 415},
		{"/invalid", "bytes=4-7,9-10", 416},
	} {
		in := transferInput{endpoint: target.URL + tc.path, subject: "viewer", token: "service"}
		r := httptest.NewRequest("GET", "/input", nil)
		r.Header.Set("Cookie", "session=private")
		r.Header.Set("Range", tc.interval)
		w := httptest.NewRecorder()
		in.read(w, r)
		if w.Code != tc.code || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s status %d", tc.path, w.Code)
		}
		if tc.code == 206 && (w.Body.String() != "data" || w.Header().Get("Content-Range") != "bytes 4-7/100") {
			t.Error("range lost")
		}
	}
}

func TestTransferConversionGates(t *testing.T) {
	s := &Service{}
	if err := s.ConnectTransferPlayback("http://acquisition:8084"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	token := strings.Repeat("k", 32)
	s.registerTransferConversion(mux, token)
	for _, tc := range []struct {
		secret, viewer, enabled, route string
		code                           int
	}{
		{"", "viewer", "true", "format", 401},
		{token, "", "true", "stream?segment=1", 403},
		{token, "viewer", "false", "format", 415},
		{token, "viewer", "false", "stream?segment=1", 415},
		{token, "viewer", "true", "stream?segment=302400", 416},
		{token, "viewer", "true", "stream", 416},
	} {
		t.Setenv("CASK_PLAYBACK_TRANSCODE", tc.enabled)
		r := httptest.NewRequest("GET", "/v1/playback/transfers/"+strings.Repeat("a", 64)+"/"+tc.route, nil)
		r.Header.Set("Authorization", "Bearer "+tc.secret)
		r.Header.Set("X-Cask-Subject", tc.viewer)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("%s: %d", tc.route, w.Code)
		}
	}
}

func TestTransferFormatRequiresTimedVideo(t *testing.T) {
	for _, source := range []string{
		`{"format":{"duration":"10"},"streams":[{"codec_name":"png","codec_type":"video","disposition":{"attached_pic":1}}]}`,
		`{"format":{"duration":"NaN"},"streams":[{"codec_type":"video","codec_name":"hevc"}]}`,
		`{"format":{"duration":"604801"},"streams":[{"codec_type":"video","codec_name":"hevc"}]}`,
	} {
		if _, ok := transferFormat([]byte(source)); ok {
			t.Fatal("accepted invalid format")
		}
	}
}
