package notifications

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/notifications/contract"
)

func canReplay(v state, j job) bool {
	i := findDestination(v, j.DestinationID)
	return j.Status == "delivered" && j.Event.Type != "notification.test" && i >= 0 && v.Destinations[i].Enabled && v.Destinations[i].Revision == j.DestinationRevision
}

// Replay is a new delivery to the same unchanged destination. The original
// delivery stays in history and the CloudEvent keeps its stable identity.
func (s *Service) Replay(id string, in contract.ReplayInput) error {
	if !ident.ValidV7(id) || !ident.ValidV7(in.DeliveryID) || in.Revision < 1 {
		return failure(400, "Invalid replay selection")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt := "replay:" + in.DeliveryID
	if prev, ok := s.state.Receipts[id]; ok {
		if prev == receipt {
			return nil
		}
		return failure(409, "Replay ID already used")
	}
	i := findJob(s.state, in.DeliveryID)
	if i < 0 {
		return failure(404, "Delivery not found")
	}
	old := s.state.Jobs[i]
	if old.Revision != in.Revision || !canReplay(s.state, old) {
		return failure(409, "Delivery or destination changed. Refresh history.")
	}
	if len(s.state.Receipts) >= maxReceipts || pending(s.state) >= maxQueue {
		return failure(503, "Notification queue is full")
	}
	next := s.state.clone()
	j, err := newJob(next.Destinations[findDestination(next, old.DestinationID)], old.Event, s.now().UTC())
	if err != nil {
		return err
	}
	j.ReplayOf = old.ID
	next.Jobs = append(next.Jobs, j)
	next.Receipts[id] = receipt
	return s.commit(next)
}

// Poll independently of the gateway and the delivery loop. Only service
// labels, elapsed time and availability are retained. Never read error bodies.
func (s *Service) RunChecks(ctx context.Context, token string) {
	targets := map[string]string{
		"notifications": config.Env("CASK_NOTIFICATIONS_URL", "http://127.0.0.1:8083"),
		"catalog":       config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"),
		"discovery":     config.Env("CASK_DISCOVERY_URL", "http://127.0.0.1:8082"),
		"acquisition":   config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084"),
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			for name, base := range targets {
				u, err := url.Parse(base)
				if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "http" && u.Scheme != "https" {
					continue
				}
				start := time.Now()
				req, err := http.NewRequestWithContext(ctx, "GET", u.JoinPath("healthz").String(), nil)
				if err != nil {
					continue
				}
				res, err := client.Do(req)
				elapsed := time.Since(start)
				healthy := err == nil && res.StatusCode == http.StatusOK
				if err == nil {
					res.Body.Close()
				}
				if ctx.Err() != nil {
					return
				}
				if name == "catalog" && healthy {
					s.checkPlex(ctx, client, u, token)
				}
				if err := s.check(name, healthy, elapsed); err != nil {
					slog.Warn("could not save service check", "service", name)
				}
			}
			timer.Reset(time.Minute)
		}
	}
}

func (s *Service) check(name string, healthy bool, elapsed time.Duration) error {
	return s.recordHealth(name, name, healthy, elapsed)
}

func (s *Service) recordHealth(name, label string, healthy bool, elapsed time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now().UTC()
	next := s.state.clone()
	i := slices.IndexFunc(next.Health, func(v contract.ServiceCheck) bool { return v.Service == name })
	if i < 0 && !healthy || i >= 0 && next.Health[i].Healthy != healthy {
		id, err := ident.NewV7()
		if err != nil {
			return err
		}
		typ := "health.failed"
		if healthy {
			typ = "health.restored"
		}
		e := contract.Event{ID: id, Type: typ, Subject: name, Time: now, Data: contract.MediaEvent{Title: label}}
		if err := s.enqueue(&next, e); err != nil {
			return err
		}
	}
	row := contract.ServiceCheck{Service: name, Healthy: healthy, Milliseconds: elapsed.Milliseconds(), At: timestamp(now)}
	next.Health = append([]contract.ServiceCheck{row}, next.Health[:min(239, len(next.Health))]...)
	return s.commit(next)
}
