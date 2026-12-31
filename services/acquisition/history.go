package acquisition

import (
	"encoding/json"
	"io"
	"math"
	"os"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

type savedChange struct {
	Binding string `json:"binding"`
	contract.TransferChange
}

const maxHistoryBytes = 64 << 20

func (s *Service) loadTransferHistory() {
	f, err := os.Open(s.path + ".transfers")
	if err != nil {
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxHistoryBytes+1))
	var history []savedChange
	if err != nil || len(data) > maxHistoryBytes || json.Unmarshal(data, &history) != nil {
		s.historyDirty = true
		return
	}
	s.history = history
}

// Thresholds are settings. Preserve small changes even when the displayed
// share ratio rounds to the same hundredth.
func sameThreshold(a, b *float64) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func sameRatio(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return math.Round(*a*100) == math.Round(*b*100)
}

// Called under queueMu only on fresh observations. A missing job or unreachable
// client says nothing about completion. Never infer a failure from absence.
func (s *Service) recordTransfers(cs []savedConnection, out *contract.AcquisitionTransferOverview) {
	bindings := make(map[string]string, len(cs))
	for _, c := range cs {
		bindings[c.ID] = c.binding()
	}
	latest := map[string]savedChange{}
	var prior []savedChange
	for _, h := range s.history {
		if h.Binding == "" || bindings[h.ConnectionID] != h.Binding {
			continue
		}
		if _, ok := latest[h.ID]; !ok {
			latest[h.ID] = h
		}
		prior = append(prior, h)
	}
	var next []savedChange
	active := map[string]bool{}
	for _, item := range out.Items {
		if item.Protocol != "torrent" {
			continue
		}
		h, ok := latest[item.ID]
		active[item.ID] = true
		if ok && sameGoal(h.SeedingGoal, item.SeedingGoal) && h.Status == item.Status && sameRatio(h.ShareRatio, item.ShareRatio) && h.RatioAction == item.RatioAction && sameThreshold(h.StopRatio, item.StopRatio) && h.Title == item.Title && h.Label == item.Label && h.Category == item.Category {
			continue
		}
		next = append(next, savedChange{Binding: bindings[item.ConnectionID], TransferChange: contract.TransferChange{
			SeedingGoal: item.SeedingGoal, SeedingSeconds: item.SeedingSeconds,
			ID: item.ID, ConnectionID: item.ConnectionID, Title: item.Title, SourceName: item.SourceName, Label: item.Label, Category: item.Category, Status: item.Status, ShareRatio: item.ShareRatio, RatioAction: item.RatioAction, StopRatio: item.StopRatio, ObservedAt: out.ObservedAt,
		}})
		delete(active, item.ID)
	}
	changed := len(next) > 0
	// Retain each active job's baseline, plus recent changes and a separate
	// failure allowance so frequent ratio updates cannot displace all failures.
	changes, failures := 0, 0
	for _, h := range prior {
		switch {
		case active[h.ID]:
			delete(active, h.ID)
		case h.Status == "failed" && failures < 1000:
			failures++
		case changes < 2000:
			changes++
		default:
			continue
		}
		next = append(next, h)
	}
	if changed || len(next) != len(s.history) {
		s.historyDirty = true
	}
	s.history = next
	for _, h := range next {
		out.History = append(out.History, h.TransferChange)
	}
	if !s.historyDirty || s.path == "" {
		return
	}
	data, err := json.Marshal(next)
	s.historyDirty = err != nil || len(data) > maxHistoryBytes || writeSnapshot(s.path+".transfers", data) != nil
	out.HistoryUnsaved = s.historyDirty
}
