package catalog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

var errNotFound = errors.New("connection not found")
var errPersistence = errors.New("could not persist connection configuration")
var errDelegationBusy = errors.New("a manager operation is in progress; try again shortly")

// Open loads the catalog's private configuration and enables durable writes.
// New remains the in-memory constructor used in isolated tests.
func Open(path string) (*Service, error) {
	cfg, err := LoadConfig(path)
	if err != nil {
		return nil, err
	}
	s, err := New(cfg)
	if err != nil {
		return nil, err
	}
	s.configPath = path
	// This operator setting is fixed at startup and cannot be changed by
	// editing a saved connection or automation route.
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CASK_MANAGERS_READ_ONLY"))) {
	case "", "false":
	case "true":
		s.managersReadOnly = true
	default:
		return nil, errors.New("CASK_MANAGERS_READ_ONLY must be true or false")
	}
	if err := s.loadMatches(); err != nil {
		return nil, err
	}
	return s, nil
}

func connection(source SourceConfig) contract.Connection {
	return contract.Connection{ID: source.ID, Name: source.Name, Kind: source.Kind, URL: source.URL, PlayerURL: source.PlayerURL, HasAPIKey: source.APIKey != ""}
}
func (s *Service) Connections() contract.ConnectionList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.ConnectionList{ManagersReadOnly: s.managersReadOnly, Connections: make([]contract.Connection, 0, len(s.config.Sources))}
	for _, source := range s.config.Sources {
		out.Connections = append(out.Connections, connection(source))
	}
	return out
}

func saveConfig(path string, cfg Config) error {
	return savePrivate(path, cfg, maxConfigBytes)
}

func savePrivate(path string, cfg any, limit int) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return errPersistence
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil || len(data) > limit {
		return errPersistence
	}
	// Atomic rename in the same directory. The private temp file is never
	// readable by group/other users; failed writes leave the previous file intact.
	f, err := os.CreateTemp(filepath.Dir(path), ".sources-*")
	if err != nil {
		return errPersistence
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return errPersistence
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return errPersistence
	}
	if err := f.Close(); err != nil {
		return errPersistence
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return errPersistence
	}
	return nil
}

func (s *Service) commitLocked(candidate Config) error {
	if err := candidate.Validate(); err != nil {
		return err
	}
	if err := saveConfig(s.configPath, candidate); err != nil {
		return err
	}
	s.config = candidate
	s.generation++
	s.cache = snapshot{}
	return nil
}
func sourceFromInput(id string, input contract.ConnectionInput, key string) SourceConfig {
	if input.APIKey != "" {
		key = input.APIKey
	}
	return SourceConfig{ID: id, Name: strings.TrimSpace(input.Name), Kind: input.Kind, URL: strings.TrimSpace(input.URL), PlayerURL: strings.TrimSpace(input.PlayerURL), APIKey: key}
}
func (s *Service) AddConnection(input contract.ConnectionInput) (contract.Connection, error) {
	if !s.delegationMu.TryLock() {
		return contract.Connection{}, errDelegationBusy
	}
	defer s.delegationMu.Unlock()
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		return contract.Connection{}, errPersistence
	}
	src := sourceFromInput("source-"+hex.EncodeToString(id[:]), input, "")
	s.mu.Lock()
	defer s.mu.Unlock()
	next := Config{Sources: append(append([]SourceConfig{}, s.config.Sources...), src)}
	if err := s.commitLocked(next); err != nil {
		return contract.Connection{}, err
	}
	return connection(src), nil
}
func (s *Service) UpdateConnection(id string, input contract.ConnectionInput) (contract.Connection, error) {
	if !s.delegationMu.TryLock() {
		return contract.Connection{}, errDelegationBusy
	}
	defer s.delegationMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := Config{Sources: append([]SourceConfig{}, s.config.Sources...)}
	for i, source := range next.Sources {
		if source.ID != id {
			continue
		}
		// A different destination must supply a key deliberately. Never carry a
		// stored upstream secret to a new endpoint or a different adapter type.
		if input.APIKey == "" && (strings.TrimSpace(input.URL) != source.URL || input.Kind != source.Kind) {
			return contract.Connection{}, errors.New("a new API key is required when changing URL or integration type")
		}
		updated := sourceFromInput(id, input, source.APIKey)
		next.Sources[i] = updated
		if err := s.commitLocked(next); err != nil {
			return contract.Connection{}, err
		}
		return connection(updated), nil
	}
	return contract.Connection{}, errNotFound
}
func (s *Service) RemoveConnection(id string) error {
	if !s.delegationMu.TryLock() {
		return errDelegationBusy
	}
	defer s.delegationMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := Config{Sources: make([]SourceConfig, 0, len(s.config.Sources))}
	found := false
	for _, source := range s.config.Sources {
		if source.ID == id {
			found = true
			continue
		}
		next.Sources = append(next.Sources, source)
	}
	if !found {
		return errNotFound
	}
	return s.commitLocked(next)
}

// TestConnection never forwards saved credentials to a caller-supplied URL;
// it uses an explicitly supplied candidate key and the same GET-only adapter.
func (s *Service) TestConnection(ctx context.Context, input contract.ConnectionInput) (contract.ConnectionTest, error) {
	src := sourceFromInput("test", input, "")
	if err := (Config{Sources: []SourceConfig{src}}).Validate(); err != nil {
		return contract.ConnectionTest{}, err
	}
	items, err := inventoryFromSource(ctx, s.client, src)
	if err != nil {
		return contract.ConnectionTest{Message: err.Error()}, nil
	}
	return contract.ConnectionTest{Connected: true, Records: len(items)}, nil
}

func decodeConnection(w http.ResponseWriter, r *http.Request) (contract.ConnectionInput, error) {
	var input contract.ConnectionInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil {
		return input, errors.New("invalid connection input")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return input, errors.New("invalid connection input")
	}
	return input, nil
}
func connectionResponse(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		status := 400
		if errors.Is(err, errNotFound) {
			status = 404
		}
		if errors.Is(err, errDelegationBusy) {
			status = 409
		}
		if errors.Is(err, errPersistence) || errors.Is(err, errOptionsUnavailable) {
			status = 503
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(value)
}
func (s *Service) registerConnections(mux *http.ServeMux, token string) {
	register := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, auth.RequireService(token, h)) }
	register("GET /v1/connections", func(w http.ResponseWriter, r *http.Request) { connectionResponse(w, s.Connections(), nil) })
	register("POST /v1/connections", func(w http.ResponseWriter, r *http.Request) {
		input, err := decodeConnection(w, r)
		if err != nil {
			connectionResponse(w, nil, err)
			return
		}
		res, err := s.AddConnection(input)
		connectionResponse(w, res, err)
	})
	register("PUT /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		input, err := decodeConnection(w, r)
		if err != nil {
			connectionResponse(w, nil, err)
			return
		}
		res, err := s.UpdateConnection(r.PathValue("id"), input)
		connectionResponse(w, res, err)
	})
	register("DELETE /v1/connections/{id}", func(w http.ResponseWriter, r *http.Request) {
		err := s.RemoveConnection(r.PathValue("id"))
		connectionResponse(w, contract.ConnectionRemoval{Removed: err == nil}, err)
	})
	register("POST /v1/connections/test", func(w http.ResponseWriter, r *http.Request) {
		input, err := decodeConnection(w, r)
		if err != nil {
			connectionResponse(w, nil, err)
			return
		}
		res, err := s.TestConnection(r.Context(), input)
		connectionResponse(w, res, err)
	})
}
