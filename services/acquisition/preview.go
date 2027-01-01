package acquisition

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type previewEngine interface {
	Buffer(context.Context, adapter.Connection, string) (contract.TransferBuffer, int)
	OpenStream(context.Context, adapter.Connection, string, string) (*http.Response, error)
}

// Match an opaque ID only against confirmed creates on this exact client
// generation. Observation, an upstream hash or an ambiguous add is insufficient.
func (s *Service) preview(id string) (previewEngine, adapter.Connection, string) {
	return s.previewFor(id, "")
}
func (s *Service) previewFor(id, viewer string) (previewEngine, adapter.Connection, string) {
	if receiptKey.MatchString(id) && !s.clientsReadOnly {
		s.writeMu.Lock()
		defer s.writeMu.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range s.state.Connections {
			if c.Kind != adapter.Engine || !s.canSubmit(c) {
				continue
			}
			binding := c.binding()
			if lease, ok := s.streams[id]; ok && lease.viewer == viewer && lease.binding == binding && time.Now().Before(lease.until) {
				d, _, _ := s.registry.Get(c.Kind)
				engine, _ := d.(previewEngine)
				conn := c.driverConnection()
				conn.Temporary = true
				return engine, conn, lease.hash
			}
			for _, r := range s.receipts {
				if r.Hash != "" && r.Binding == binding && adapter.OpaqueID(c.ID, r.Hash) == id {
					d, _, _ := s.registry.Get(c.Kind)
					engine, _ := d.(previewEngine)
					return engine, c.driverConnection(), r.Hash
				}
			}
		}
	}
	return nil, adapter.Connection{}, ""
}
func (s *Service) registerPreview(mux *http.ServeMux, token string) {
	for _, suffix := range []string{"", "/stream"} {
		mux.Handle("GET /v1/playback/transfers/{id}"+suffix, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			if r.Header.Get("X-Cask-Subject") == "" {
				w.WriteHeader(403)
				return
			}
			engine, c, hash := s.previewFor(r.PathValue("id"), r.Header.Get("X-Cask-Subject"))
			if engine == nil {
				respond(w, nil, fail(404, "No confirmed transfer"))
				return
			}
			if suffix == "" {
				b, code := engine.Buffer(r.Context(), c, hash)
				if code != 200 {
					respond(w, nil, fail(code, "Cannot check transfer"))
					return
				}
				respond(w, b, nil)
				return
			}
			interval := r.Header.Get("Range")
			if len(interval) > 128 || strings.Contains(interval, ",") {
				w.WriteHeader(416)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 6*time.Hour)
			defer cancel()
			res, err := engine.OpenStream(ctx, c, hash, interval)
			if err != nil {
				w.WriteHeader(503)
				return
			}
			defer res.Body.Close()
			switch res.StatusCode {
			case 409, 404, 416:
				w.WriteHeader(res.StatusCode)
				return
			case 200, 206:
			default:
				w.WriteHeader(503)
				return
			}
			switch res.Header.Get("Content-Type") {
			case "video/mp4", "video/webm", "video/x-matroska":
			default:
				w.WriteHeader(415)
				return
			}
			for _, name := range []string{"Content-Type", "Accept-Ranges", "Content-Length", "Content-Range"} {
				if value := res.Header.Get(name); value != "" {
					w.Header().Set(name, value)
				}
			}
			w.WriteHeader(res.StatusCode)
			_, _ = io.Copy(w, res.Body)
		})))
	}
}
