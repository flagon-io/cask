package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications/contract"
)

// Submission, approval, native movie import and later admin cancellation.
const maxOutbox = maxRequests * 4

type notificationRelay struct {
	target *url.URL
	token  string
	client *http.Client
}

func (s *Service) ConnectNotifications(base, token string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || token == "" {
		return errors.New("invalid notifications connection")
	}
	s.relay = &notificationRelay{target: u.JoinPath("v1", "events"), token: token, client: &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}}}
	return nil
}

// appendEvent is part of the SAME state commit as the request mutation; no
// downstream service availability is required to accept a request or decision.
func appendEvent(next *state, r contract.Request) error {
	return appendRequestEvent(next, r, "request."+r.Status, r.UpdatedAt)
}

// A fulfillment event carries the current decision and its version. It has
// its own event ID and occurrence time, without changing request history.
func appendRequestEvent(next *state, r contract.Request, typ, occurred string) error {
	next.Outbox = slices.Clip(next.Outbox)
	return stageEvent(next, r, typ, occurred)
}

func stageEvent(next *state, r contract.Request, typ, occurred string) error {
	if len(next.Outbox) >= maxOutbox {
		return failure(503, "Request event backlog is full")
	}
	id, err := ident.NewV7()
	if err != nil {
		return failure(503, "Could not create request event")
	}
	at, err := time.Parse(time.RFC3339Nano, occurred)
	if err != nil {
		return failure(503, "Invalid request event time")
	}
	version := 2
	if r.Status == "pending" {
		typ = "request.submitted"
		version = 1
	}
	if r.Status == "approved" && r.ApprovalMode == "automatic" {
		version = 1
	}
	if r.Status == "cancelled" && r.ApprovalMode == "manual" {
		version = 3
	}
	if r.Status == "cancelled" && r.ApprovalMode == "automatic" {
		version = 2
	}
	title := r.Media.Title
	if r.Season != nil {
		if *r.Season == 0 {
			title += " · Specials"
		} else {
			title += " · Season " + strconv.Itoa(*r.Season)
		}
	}
	event := notifications.Event{Member: notifications.MemberKey(r.RequestedBy), ID: id, Type: typ, Subject: r.ID, Time: at.UTC(), Data: notifications.MediaEvent{ID: r.ID, Title: title, Kind: r.Media.Kind, TMDBID: r.Media.TMDBID, Status: r.Status, ApprovalMode: r.ApprovalMode, Version: version}}
	next.Outbox = append(next.Outbox, event)
	return nil
}
func (s *Service) notificationBacklog() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.state.Outbox)
}
func (s *Service) relayOne(ctx context.Context) (bool, error) {
	s.mu.Lock()
	if len(s.state.Outbox) == 0 {
		s.mu.Unlock()
		return false, nil
	}
	e := s.state.Outbox[0]
	s.mu.Unlock()
	b, err := json.Marshal(e.Data)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.relay.target.String(), bytes.NewReader(b))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+s.relay.token)
	req.Header.Set("Content-Type", "application/json")
	if e.Member != "" {
		req.Header.Set("X-Cask-Member", e.Member)
	}
	req.Header.Set("Ce-Specversion", "1.0")
	req.Header.Set("Ce-Source", "/discovery")
	req.Header.Set("Ce-Id", e.ID)
	req.Header.Set("Ce-Type", e.Type)
	req.Header.Set("Ce-Subject", e.Subject)
	req.Header.Set("Ce-Time", e.Time.UTC().Format(time.RFC3339Nano))
	res, err := s.relay.client.Do(req)
	if err != nil {
		return false, errors.New("notifications unavailable")
	}
	defer res.Body.Close()
	var ack notifications.Ack
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&ack) != nil || !ack.Accepted {
		return false, errors.New("notifications did not acknowledge event")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.state.Outbox) == 0 || s.state.Outbox[0].ID != e.ID {
		return false, nil
	}
	next := s.state
	next.Outbox = slices.Clone(next.Outbox[1:])
	return true, s.commit(next)
}

// RunRelay performs bounded, jittered retries until the durable consumer
// acknowledges. A relay failure cannot roll back a request. On restart the
// head event is replayed with the same UUID, and the receiver deduplicates.
func (s *Service) RunRelay(ctx context.Context) {
	if s.relay == nil {
		return
	}
	attempts := 0
	for {
		if ctx.Err() != nil {
			return
		}
		progressed, err := s.relayOne(ctx)
		delay := 500 * time.Millisecond
		if progressed && err == nil {
			attempts = 0
			continue
		}
		if err != nil {
			attempts = min(attempts+1, 8)
			if attempts == 1 || attempts == 8 {
				slog.Warn("notification outbox waiting for acknowledgement")
			}
			cap := min(time.Second*time.Duration(1<<attempts), time.Minute)
			delay = time.Second + time.Duration(rand.Int64N(int64(cap)))
		} else {
			attempts = 0
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Only durable transitions create alerts. Never forward a client error,
// release name, file path or upstream response to a provider.
func (next *state) alertFailure(target string, m contract.Media, request bool, e contract.FulfillmentEvent) error {
	if m.TMDBID < 1 || m.Title == "" {
		return nil
	}
	if request {
		for _, r := range next.Requests {
			if r.ID == target && r.Status == "approved" && len(r.ID) == 32 {
				return appendRequestEvent(next, r, "request.failed", e.At)
			}
		}
		return nil
	}
	if !ident.ValidV7(target) {
		return nil
	}
	if len(next.Outbox) >= maxOutbox {
		return failure(503, "Request event backlog is full")
	}
	at, err := time.Parse(time.RFC3339Nano, e.At)
	if err != nil {
		return err
	}
	title := shorten(m.Title, 180)
	if m.Kind == "series" {
		title += " S" + strconv.Itoa(m.SeasonNumber) + "E" + strconv.Itoa(m.EpisodeNumber)
	}
	event := notifications.Event{ID: e.ID, Type: "monitor.failed", Subject: target, Time: at, Data: notifications.MediaEvent{ID: target, Title: title, Kind: m.Kind, TMDBID: m.TMDBID, Version: 1, Status: "failed"}}
	next.Outbox = append(slices.Clone(next.Outbox), event)
	return nil
}
