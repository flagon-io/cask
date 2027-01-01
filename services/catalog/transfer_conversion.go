package catalog

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Keep the first segment short so playback can start with few available pieces.
const transferSeconds = 2

func (s *Service) ConnectTransferPlayback(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid acquisition connection")
	}
	s.transferEndpoint = u.JoinPath("v1", "playback", "transfers").String()
	return nil
}

type transferInput struct {
	endpoint, subject, token string
}

var verifiedReader = &http.Client{
	Timeout:       18 * time.Second,
	Transport:     &http.Transport{DisableCompression: true, MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Every seek re-checks the confirmed receipt, current client binding and
// permission in Acquisition. Forward only one byte range and no caller headers.
func (in transferInput) read(w http.ResponseWriter, r *http.Request) {
	interval := r.Header.Get("Range")
	if len(interval) > 128 || strings.Contains(interval, ",") || interval != "" && !strings.HasPrefix(interval, "bytes=") {
		w.WriteHeader(416)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", in.endpoint, nil)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	req.Header.Set("Authorization", "Bearer "+in.token)
	req.Header.Set("X-Cask-Subject", in.subject)
	if interval != "" {
		req.Header.Set("Range", interval)
	}
	resp, err := verifiedReader.Do(req)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 && resp.StatusCode != 206 || resp.Header.Get("Content-Type") != "video/x-matroska" {
		w.WriteHeader(415)
		return
	}
	for _, key := range []string{"Content-Type", "Content-Length", "Accept-Ranges", "Content-Range"} {
		if v := resp.Header.Get(key); v != "" {
			w.Header().Set(key, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// A short-lived loopback input lets FFmpeg seek to cues without exposing
// the service token or accepting a URL, file path or format from the viewer.
func (in transferInput) run(ctx context.Context, tool string, start uint64) ([]byte, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer listener.Close()
	path := "/" + rand.Text()
	address := listener.Addr().String()
	var reads atomic.Int32
	srv := &http.Server{
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 2 * time.Second, MaxHeaderBytes: 8192,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.Host != address || r.RequestURI != path || reads.Add(1) > 32 {
				w.WriteHeader(404)
				return
			}
			in.read(w, r)
		}),
	}
	go srv.Serve(listener)
	defer srv.Close()
	source := "http://" + address + path
	args := []string{"-v", "error", "-protocol_whitelist", "http,tcp", "-format_whitelist", "matroska,webm", "-f", "matroska", "-probesize", "262144", "-analyzeduration", "250000"}
	limit := 8 << 20
	if tool == "ffprobe" {
		limit = 256 << 10
		args = append(args, "-show_entries", "format=duration:stream=codec_type,codec_name:stream_disposition=attached_pic", "-of", "json", source)
	} else {
		args = append(args, segmentArguments(source, start, transferSeconds)...)
	}
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out := mediaBuffer{limit: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.data.Bytes(), nil
}

func transferFormat(data []byte) (contract.PlaybackFormat, bool) {
	var result struct {
		Format  struct{ Duration string }
		Streams []struct {
			Codec       string `json:"codec_name"`
			Type        string `json:"codec_type"`
			Disposition struct {
				Cover int `json:"attached_pic"`
			}
		}
	}
	var out contract.PlaybackFormat
	if json.Unmarshal(data, &result) != nil {
		return out, false
	}
	duration, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil || !(duration > 0 && duration <= 604800) {
		return out, false
	}
	out.DurationSeconds = duration
	out.SegmentSeconds = transferSeconds
	out.MIME = "video/x-matroska"
	for _, st := range result.Streams {
		if st.Type == "video" && st.Disposition.Cover == 0 && out.Video == "" {
			out.Video = st.Codec
		}
		if st.Type == "audio" && out.Audio == "" {
			out.Audio = st.Codec
		}
	}
	return out, out.Video != ""
}

func (s *Service) registerTransferConversion(mux *http.ServeMux, token string) {
	for _, action := range []string{"format", "stream"} {
		mux.Handle("GET /v1/playback/transfers/{id}/"+action, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			id, subject := r.PathValue("id"), r.Header.Get("X-Cask-Subject")
			if subject == "" || len(subject) > 256 || !playbackKey.MatchString(id) {
				w.WriteHeader(403)
				return
			}
			if !compatibilityEnabled() || s.transferEndpoint == "" {
				w.WriteHeader(415)
				return
			}
			slots, timeout, tool := probeSlots, 8*time.Second, "ffprobe"
			var start uint64
			if action == "stream" {
				index, err := strconv.ParseUint(r.URL.Query().Get("segment"), 10, 32)
				if err != nil || index*transferSeconds >= 604800 || r.Header.Get("Range") != "" {
					w.WriteHeader(416)
					return
				}
				start = index * transferSeconds
				slots, timeout, tool = conversionSlots, 18*time.Second, "ffmpeg"
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				w.WriteHeader(503)
				return
			}
			in := transferInput{s.transferEndpoint + "/" + id + "/stream", subject, token}
			data, err := in.run(ctx, tool, start)
			if err != nil || len(data) == 0 {
				w.WriteHeader(503)
				return
			}
			if action == "format" {
				format, ok := transferFormat(data)
				if !ok {
					w.WriteHeader(415)
					return
				}
				connectionResponse(w, format, nil)
				return
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data)
		})))
	}
}
