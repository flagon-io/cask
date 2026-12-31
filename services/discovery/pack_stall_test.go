package discovery

import (
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func testPackStall(t *testing.T, mode string, s *Service, open func() *Service, ids []string, group string, hold *atomic.Bool, started <-chan struct{}, resume chan struct{}) {
	t.Helper()
	now := time.Now().UTC()
	for _, id := range ids {
		j := s.state.Jobs[id]
		updateJob(&j, "waiting", "Downloading")
		j.Watch = &transferWatch{Since: now.Add(-3 * time.Hour), Checked: now, Progress: 0.35}
		putJob(&s.state, id, j)
	}
	first, second := ids[0], ids[1]
	review := func() contract.PackReplacementWrite {
		p, err := s.packReplacement(second)
		if err != nil || !p.OnStall || !slices.Equal(p.Waiting, []string{"S01E01", "S01E02"}) || len(p.Failed) != 0 {
			t.Fatal("unexpected review", p, err)
		}
		return p.PackReplacementWrite
	}
	stale := review()
	peer := s.state.Jobs[first]
	peer.Display.Revision++
	putJob(&s.state, first, peer)
	if _, err := s.replacePack(t.Context(), second, stale); err == nil {
		t.Fatal("ignored a peer change")
	}
	in := review()
	in.OnStall = false
	if _, err := s.replacePack(t.Context(), second, in); err == nil {
		t.Fatal("skipped an active pack without observing a stall")
	}
	for reason, modify := range map[string]func(*fulfillmentJob){
		"unknown progress": func(j *fulfillmentJob) { j.Watch = nil },
		"outage":           func(j *fulfillmentJob) { j.PollErrors = 1 },
		"stale":            func(j *fulfillmentJob) { j.Watch = &transferWatch{Checked: now.Add(-4 * time.Minute)} },
		"client":           func(j *fulfillmentJob) { j.ClientBinding = "changed" },
		"transfer":         func(j *fulfillmentJob) { j.Hash = "other" },
		"mixed protocols":  func(j *fulfillmentJob) { j.Usenet = !j.Usenet },
		"budget":           func(j *fulfillmentJob) { j.PackRetries = automaticLimit },
		"failed import":    func(j *fulfillmentJob) { j.Display.Status = "import_failed" },
	} {
		other := peer
		modify(&other)
		putJob(&s.state, first, other)
		if _, err := s.packReplacement(second); err == nil {
			t.Fatal("offered unsafe recovery", reason)
		}
	}
	putJob(&s.state, first, peer)
	if result, err := s.replacePack(t.Context(), second, review()); err != nil || result.Count != 2 {
		t.Fatal(result, err)
	}
	s = open()
	for _, id := range ids {
		j := s.state.Jobs[id]
		if !j.ReplaceStall || j.Watch != nil || j.AutoReplace {
			t.Fatal("permission or pre-approval sample leaked")
		}
		j.Watch = &transferWatch{Since: now.Add(-3 * time.Hour), Checked: now, Progress: 0.35}
		if id == second {
			j.NextAttempt = now.Add(time.Hour)
		}
		putJob(&s.state, id, j)
	}
	peer = s.state.Jobs[second]
	for _, watch := range []*transferWatch{nil, {Since: now, Checked: now, Progress: 0.35}, {Since: now.Add(-3 * time.Hour), Checked: now, Progress: 0.36}} {
		other := peer
		other.Watch = watch
		putJob(&s.state, second, other)
		if _, err := s.state.reviewPackStall(first, true); err == nil {
			t.Fatal("one stalled row authorized a shared skip")
		}
	}
	putJob(&s.state, second, peer)
	if mode == "cancel" {
		hold.Store(true)
		done := make(chan error, 1)
		go func() { _, err := s.importOne(t.Context()); done <- err }()
		select {
		case <-started:
		case err := <-done:
			t.Fatal("missed fresh check", err)
		case <-time.After(5 * time.Second):
			close(resume)
			t.Fatal("timed out")
		}
		result, err := s.changeMonitor(second, contract.MonitorWrite{Revision: peer.Display.Revision, MonitorAction: contract.MonitorAction{Action: "review_stall"}})
		close(resume)
		if pollErr := <-done; pollErr != nil || err != nil || result.Count != 2 {
			t.Fatal(result, err, pollErr)
		}
	} else if ok, err := s.importOne(t.Context()); err != nil || !ok {
		t.Fatal("poll", ok, err)
	}
	s = open()
	replace := mode == "partial" || mode == "missing" || mode == "usenet"
	if (len(s.state.PackSkips) == 1) != replace || replace && !s.state.PackSkips[0].Details[0].Automatic {
		t.Fatal("unexpected exclusions", s.state.PackSkips)
	}
	for _, id := range ids {
		j := s.state.Jobs[id]
		switch {
		case mode == "cancel" || mode == "unknown":
			if j.Display.Status != "waiting" || j.Hash != "original" || j.ReplaceStall != (mode == "unknown") {
				t.Fatal("original job changed", j)
			}
		case mode == "all" || mode == "partial" && id == second:
			if j.Display.Status != "available" || j.Hash != "original" || j.ReplaceStall {
				t.Fatal("available episode replaced", j)
			}
		default:
			if j.Display.Status != "monitoring" || j.PackGroup == group || j.Hash != "" || j.ReplaceStall || j.AutoReplace || j.PackRetries != 1 || j.Display.Message != stallRetryMessage {
				t.Fatal("wrong replacement settings", j)
			}
		}
	}
}
