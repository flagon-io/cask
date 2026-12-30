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
	sourceDownload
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
	return c.usageAt(s.budgetNow())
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
	case sourceDownload:
		slot = &health.Download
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
		var limited *adapter.RateLimit
		if errors.As(err, &limited) {
			next.Failure = "rate_limit"
			previous, _ := time.Parse(time.RFC3339Nano, health.RetryAt)
			if limited.Until.After(previous) {
				health.RetryAt = limited.Until.UTC().Format(time.RFC3339Nano)
			}
		} else if adapter.CredentialsRejected(err) {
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

// A skipped call is not another failed check. Keep the original retry
// deadline until it expires, even if another in-flight request succeeds.
func (s *Service) cooldown(c savedConnection) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cooldownLocked(c)
}

func (s *Service) cooldownLocked(c savedConnection) error {
	raw := s.health[c.binding()].RetryAt
	if raw != "" {
		if until, e := time.Parse(time.RFC3339Nano, raw); e == nil && until.After(time.Now()) {
			return &adapter.RateLimit{Until: until}
		}
	}
	return nil
}

type indexerRequest struct {
	text          string
	tv            *adapter.TVQuery
	category      []int
	limit, offset int
}

func (s *Service) queryIndexer(ctx context.Context, c savedConnection, driver adapter.Searcher, mode queryMode, req indexerRequest) (adapter.SearchPage, error) {
	if err := ctx.Err(); err != nil {
		return adapter.SearchPage{}, err
	}
	if err := s.reserveQuery(c, mode); err != nil {
		return adapter.SearchPage{}, err
	}
	if c.RSSHistoryDays > 0 {
		page, err := s.rssPage(ctx, c, req)
		s.observeSource(ctx, c, sourceSearch, err)
		return page, err
	}
	if paged, ok := driver.(adapter.PagedSearcher); ok {
		page, err := paged.Page(ctx, c.driverConnection(), req.text, req.tv, req.category, req.limit, req.offset)
		s.observeSource(ctx, c, sourceSearch, err)
		return page, err
	}
	var items []adapter.Release
	var more bool
	var err error
	if req.tv != nil {
		tv, ok := driver.(adapter.TVSearcher)
		if !ok {
			return adapter.SearchPage{}, fail(400, "Indexer does not support structured TV queries")
		}
		items, more, err = tv.SearchTV(ctx, c.driverConnection(), *req.tv, req.category, req.limit, req.offset)
	} else {
		items, more, err = driver.Search(ctx, c.driverConnection(), req.text, req.category, req.limit, req.offset)
	}
	s.observeSource(ctx, c, sourceSearch, err)
	return adapter.SearchPage{Items: items, More: more, NextOffset: req.offset + len(items)}, err
}
