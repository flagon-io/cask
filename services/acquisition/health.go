package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type sourceOperation int

const (
	sourceSearch sourceOperation = iota
	sourceFeed
	sourceProbe
)

// Health is disposable observation data. Never let missing or corrupt
// diagnostics prevent opening the actual configuration.
func (s *Service) loadHealth() {
	f, err := os.Open(s.path + ".health")
	if err != nil {
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	var stored map[string]contract.SourceHealth
	if err != nil || len(data) > maxStateBytes || json.Unmarshal(data, &stored) != nil {
		return
	}
	for _, c := range s.state.Connections {
		if h, ok := stored[c.binding()]; ok {
			s.health[c.binding()] = h
		}
	}
}

// Caller holds s.mu. Only response copies carry health data.
func (s *Service) withHealth(c savedConnection) savedConnection {
	if h, ok := s.health[c.binding()]; ok {
		c.Health = &h
	}
	return c
}

// Record completed reads separately so a successful capabilities probe
// cannot mask a broken search or recent feed. Never store raw errors.
func (s *Service) observeSource(ctx context.Context, c savedConnection, op sourceOperation, err error) {
	if errors.Is(ctx.Err(), context.Canceled) || !c.Enabled {
		return
	}
	s.healthMu.Lock()
	defer s.healthMu.Unlock()
	s.mu.Lock()
	key := c.binding()
	current := false
	snapshot := make(map[string]contract.SourceHealth)
	for _, saved := range s.state.Connections {
		k := saved.binding()
		if k == key {
			current = true
		}
		if h, ok := s.health[k]; ok {
			snapshot[k] = h
		}
	}
	if !current {
		s.mu.Unlock()
		return
	}
	health := snapshot[key]
	slot := &health.Search
	switch op {
	case sourceFeed:
		slot = &health.Feed
	case sourceProbe:
		slot = &health.Probe
	}
	var next contract.SourceCheck
	if *slot != nil {
		next = **slot
	}
	// Coalesce repeated successful checks. Record failures and recoveries immediately.
	checked := time.Now().UTC()
	persist := err != nil || *slot == nil || next.Failures > 0 || checked.Sub(s.healthSaved) >= time.Minute
	now := checked.Format(time.RFC3339Nano)
	if err == nil {
		next.LastSuccess = now
		next.Failures = 0
		next.Failure = ""
	} else {
		next.LastFailure = now
		next.Failures = min(next.Failures+1, 1000000)
		next.Failure = "unavailable"
		if adapter.CredentialsRejected(err) {
			next.Failure = "credentials"
		} else if ctx.Err() == context.DeadlineExceeded {
			next.Failure = "timeout"
		}
	}
	*slot = &next
	snapshot[key] = health
	s.health = snapshot
	s.mu.Unlock()
	// Do not hold the configuration lock during disk I/O or invalidate
	// release selections when an observation changes.
	if s.path != "" && persist {
		data, e := json.Marshal(snapshot)
		if e == nil && writeSnapshot(s.path+".health", data) == nil {
			s.healthSaved = checked
		}
	}
}
