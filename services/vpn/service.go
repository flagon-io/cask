// Package vpn owns the optional gateway's private profile and routing policy.
package vpn

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/vpn/contract"
)

type Service struct {
	mu           sync.Mutex
	path         string
	saved        contract.VPNSave
	status       contract.VPNStatus
	locations    []contract.VPNLocations
	wake         chan struct{}
	epoch        uint64
	healthyUntil time.Time
}

func Open(path string) (*Service, error) {
	s := &Service{path: path, wake: make(chan struct{}, 1)}
	s.status = contract.VPNStatus{Managed: true, State: "setup", Providers: Providers, Settings: contract.Settings{Provider: "pia", Protocol: "wireguard", Routes: contract.VPNRoutes{Torrents: "paused"}}}
	// Bare installations and older images can still use manual entry.
	if data, err := os.ReadFile("/vpn-locations.json"); err == nil {
		var groups []contract.VPNLocations
		if json.Unmarshal(data, &groups) == nil {
			s.locations = groups
		}
	}
	b, e := os.ReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return s, nil
	}
	if e != nil || json.Unmarshal(b, &s.saved) != nil || s.saved.Revision < 1 {
		return nil, errors.New("cannot load gateway configuration")
	}
	if _, e = prepare(s.saved, contract.VPNSave{Settings: s.saved.Settings}); e != nil {
		return nil, e
	}
	s.status.Settings = s.saved.Settings
	s.status.State = "connecting"
	return s, nil
}

func store(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".gateway-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); e != nil {
		return e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s *Service) schedule() {
	s.epoch++
	s.healthyUntil = time.Time{}
	s.status = contract.VPNStatus{Managed: true, Providers: Providers, Settings: s.saved.Settings, State: "connecting"}
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) ready() bool {
	return s.status.State == "connected" && time.Now().Before(s.healthyUntil)
}

func (s *Service) route(scope string) string {
	if s.saved.Revision == 0 {
		return "paused"
	}
	r := s.saved.Routes
	switch scope {
	case "torrents":
		if r.Torrents != "vpn" {
			return r.Torrents
		}
	case "sources":
		if !r.Sources {
			return "direct"
		}
	case "feeds":
		if !r.Feeds {
			return "direct"
		}
	case "metadata":
		if !r.Metadata {
			return "direct"
		}
	default:
		return "paused"
	}
	if s.ready() {
		return "vpn"
	}
	return "paused"
}

func request(w http.ResponseWriter, r *http.Request, in any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	d.DisallowUnknownFields()
	return d.Decode(in) == nil && d.Decode(new(any)) == io.EOF
}
func reject(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func (s *Service) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/routes/{scope}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		route := s.route(r.PathValue("scope"))
		if route != "direct" && route != "vpn" {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, route)
	})
	admin := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Cask-Admin") != "true" {
			w.WriteHeader(403)
			return
		}
		var in contract.VPNSave
		var action contract.VPNAction
		if r.Method == "PUT" && !request(w, r, &in) || r.Method == "POST" && !request(w, r, &action) {
			reject(w, 400, "Invalid gateway request.")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		switch r.Method {
		case "PUT":
			if in.Revision != s.saved.Revision {
				reject(w, 412, "VPN settings changed. Reload before saving.")
				return
			}
			next, err := prepare(s.saved, in)
			if err != nil {
				reject(w, 422, err.Error())
				return
			}
			if next != s.saved {
				reconnect := next
				reconnect.Routes = s.saved.Routes
				next.Revision++
				data, _ := json.Marshal(next)
				if store(s.path, data) != nil {
					reject(w, 503, "Could not save VPN settings.")
					return
				}
				changed := reconnect != s.saved
				s.saved = next
				s.status.Settings = next.Settings
				if changed {
					s.schedule()
				}
			}
		case "POST":
			if s.saved.Revision == 0 || s.saved.Revision != action.Revision {
				reject(w, 412, "Save or reload VPN settings first.")
				return
			}
			switch action.Action {
			case "reconnect":
				s.schedule()
			case "test":
				if !s.ready() {
					reject(w, 409, "Wait for a healthy tunnel before testing.")
					return
				}
				s.status.State = "testing"
				s.status.KillSwitch = ""
				s.status.ExitIP = ""
				select {
				case s.wake <- struct{}{}:
				default:
				}
			default:
				reject(w, 422, "Unknown VPN action.")
				return
			}
		}
		status := s.status
		if r.Method == http.MethodGet && r.URL.Query().Get("locations") == "true" {
			status.Locations = s.locations
		}
		if status.State == "connected" && !s.ready() {
			status.State = "blocked"
			status.ExitIP = ""
			status.Message = "Waiting for a fresh gateway health check."
		}
		_ = json.NewEncoder(w).Encode(status)
	}
	mux.HandleFunc("GET /v1/vpn", admin)
	mux.HandleFunc("PUT /v1/vpn", admin)
	mux.HandleFunc("POST /v1/vpn/check", admin)
	return auth.RequireService(token, mux)
}
