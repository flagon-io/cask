package notifications

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/notifications/contract"
)

func respond(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		status, message := 503, "Notification service unavailable"
		if e, ok := err.(serviceError); ok {
			status, message = e.status, e.message
		}
		w.WriteHeader(status)
		v = map[string]string{"message": message}
	}
	_ = json.NewEncoder(w).Encode(v)
}
func decode(w http.ResponseWriter, r *http.Request, out any, strict bool) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	if strict {
		d.DisallowUnknownFields()
	}
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return failure(400, "Invalid notification input")
	}
	return nil
}
func (s *Service) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, map[string]string{"status": "ok", "service": "notifications"}, nil)
	})
	register := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, auth.RequireService(token, fn)) }
	register("PUT /v1/replays/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in contract.ReplayInput
		err := decode(w, r, &in, true)
		if err == nil {
			err = s.Replay(r.PathValue("id"), in)
		}
		respond(w, contract.Ack{Accepted: err == nil}, err)
	})
	personal := func(pattern string, fn func(http.ResponseWriter, string, *http.Request) (any, error)) {
		register(pattern, func(w http.ResponseWriter, r *http.Request) {
			key := contract.MemberKey(r.Header.Get("X-Cask-Subject"))
			if key == "" {
				respond(w, nil, failure(401, "Member identity required"))
				return
			}
			data, err := fn(w, key, r)
			respond(w, data, err)
		})
	}
	personal("GET /v1/browser", func(w http.ResponseWriter, key string, r *http.Request) (any, error) { return s.browser(key) })
	personal("PUT /v1/browser", func(w http.ResponseWriter, key string, r *http.Request) (any, error) {
		var in contract.BrowserPreferences
		err := decode(w, r, &in, true)
		if err == nil {
			err = s.preferences(key, in)
		}
		return contract.Ack{Accepted: err == nil}, err
	})
	personal("PUT /v1/browser/{id}", func(w http.ResponseWriter, key string, r *http.Request) (any, error) {
		var in contract.BrowserRegistration
		err := decode(w, r, &in, true)
		if err == nil {
			err = s.device(key, r.PathValue("id"), &in)
		}
		return contract.Ack{Accepted: err == nil}, err
	})
	personal("DELETE /v1/browser/{id}", func(w http.ResponseWriter, key string, r *http.Request) (any, error) {
		err := s.device(key, r.PathValue("id"), nil)
		return contract.Ack{Accepted: err == nil}, err
	})
	register("GET /v1/overview", func(w http.ResponseWriter, _ *http.Request) { respond(w, s.Overview(), nil) })
	register("PUT /v1/destinations/{id}", func(w http.ResponseWriter, r *http.Request) {
		var input contract.DestinationInput
		if err := decode(w, r, &input, true); err != nil {
			respond(w, nil, err)
			return
		}
		d, err := s.Save(r.PathValue("id"), input)
		respond(w, d, err)
	})
	register("DELETE /v1/destinations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !ident.ValidV7(r.PathValue("id")) {
			respond(w, nil, failure(400, "Invalid destination ID"))
			return
		}
		err := s.Remove(r.PathValue("id"))
		respond(w, contract.Ack{Accepted: err == nil}, err)
	})
	register("PUT /v1/tests/{id}", func(w http.ResponseWriter, r *http.Request) {
		var input contract.TestInput
		if err := decode(w, r, &input, true); err != nil {
			respond(w, nil, err)
			return
		}
		err := s.Test(r.PathValue("id"), input.DestinationID)
		respond(w, contract.Ack{Accepted: err == nil}, err)
	})
	register("PUT /v1/deliveries/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		var input contract.RetryInput
		if err := decode(w, r, &input, true); err != nil {
			respond(w, nil, err)
			return
		}
		err := s.Retry(r.PathValue("id"), input.Revision)
		respond(w, contract.Ack{Accepted: err == nil}, err)
	})
	register("POST /v1/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Ce-Specversion") != "1.0" || r.Header.Get("Ce-Source") != "/discovery" {
			respond(w, nil, failure(400, "Invalid CloudEvent envelope"))
			return
		}
		at, err := time.Parse(time.RFC3339Nano, r.Header.Get("Ce-Time"))
		if err != nil {
			respond(w, nil, failure(400, "Invalid CloudEvent time"))
			return
		}
		event := contract.Event{ID: r.Header.Get("Ce-Id"), Type: r.Header.Get("Ce-Type"), Subject: r.Header.Get("Ce-Subject"), Time: at.UTC()}
		if err := decode(w, r, &event.Data, false); err != nil {
			respond(w, nil, err)
			return
		}
		err = s.ingest(event, r.Header.Get("X-Cask-Member"))
		respond(w, contract.Ack{Accepted: err == nil}, err)
	})
	return mux
}
