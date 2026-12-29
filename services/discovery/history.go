package discovery

import (
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const historyLimit = 2048
const clientFailureMessage = "The client reports a download error. Check the transfer and retry."

type historyRecord struct {
	Sequence int64                     `json:"sequence"`
	Target   string                    `json:"target"`
	Event    contract.FulfillmentEvent `json:"event"`
}

func validHistory(rows []historyRecord) bool {
	if len(rows) > historyLimit {
		return false
	}
	var seq int64
	for _, row := range rows {
		e := row.Event
		if _, err := time.Parse(time.RFC3339Nano, e.At); err != nil || !ident.ValidV7(e.ID) || row.Sequence <= seq || row.Target == "" || !historyStatus(e.Status) {
			return false
		}
		seq = row.Sequence
	}
	return true
}

func historyStatus(status string) bool {
	switch status {
	case "monitoring", "queued", "waiting", "submitted", "importing", "imported", "available", "delegated", "already_managed", "blocked", "needs_review", "cancelled", "retrying", "reconciling", "import_failed", "client_failed", "automatic_retry", "stall_retry", "skipped", "unavailable", "stalled", "removed":
		return true
	}
	return false
}

// Compare durable transitions, not worker attempts. A client failure may
// move straight into a new search in the same transaction.
func historyChange(old, j *fulfillmentJob) string {
	if j.Display.ID == "" {
		if old.Display.ID != "" {
			return "removed"
		}
		return ""
	}
	if old.Display.ID != "" && old.Display.ID == j.Display.ID && old.Display.Revision == j.Display.Revision {
		return ""
	}
	if old.Hash != "" && j.Display.Status == "monitoring" {
		if j.PackRetries > old.PackRetries || len(j.Skipped) > len(old.Skipped) && j.Skipped[len(j.Skipped)-1].Automatic {
			if old.ReplaceStall && j.Display.Message == stallRetryMessage {
				return "stall_retry"
			}
			return "automatic_retry"
		}
		if len(j.Excluded) > len(old.Excluded) || old.PackGroup != "" && j.PackGroup != "" && old.PackGroup != j.PackGroup {
			return "skipped"
		}
	}
	if j.Display.Status == "waiting" {
		if j.PollErrors > 0 && old.PollErrors == 0 {
			return "unavailable"
		}
		if j.stalled() && !old.stalled() {
			return "stalled"
		}
		if j.PollErrors == 0 && !j.stalled() && (old.PollErrors > 0 || old.stalled()) {
			return "waiting"
		}
	}
	if old.Display.Status == j.Display.Status && old.Display.ID == j.Display.ID {
		return ""
	}
	if j.Display.Status == "import_failed" && (j.PackClientFailed || j.Display.Message == clientFailureMessage) {
		return "client_failed"
	}
	if historyStatus(j.Display.Status) {
		return j.Display.Status
	}
	return ""
}

func (next *state) recordHistory(prior state) error {
	if len(prior.Jobs) == 0 && len(next.Jobs) == 0 {
		return nil
	}
	var added []historyRecord
	var seq int64
	if n := len(prior.History); n != 0 {
		seq = prior.History[n-1].Sequence
	}
	record := func(target string, m contract.Media, request bool) error {
		old, j := prior.Jobs[target], next.Jobs[target]
		status := historyChange(&old, &j)
		if status == "" {
			return nil
		}
		id, err := ident.NewV7()
		if err != nil {
			return failure(503, "Could not record fulfillment history")
		}
		source := j
		if status == "automatic_retry" || status == "stall_retry" || status == "skipped" || status == "removed" {
			source = old
		}
		e := contract.FulfillmentEvent{
			FulfillmentMilestone: contract.FulfillmentMilestone{ID: id, At: time.Now().UTC().Format(time.RFC3339Nano), Status: status},
			Media:                contract.Media{Title: shorten(m.Title, 180), Year: m.Year, Kind: m.Kind, TMDBID: m.TMDBID, SeasonNumber: m.SeasonNumber, EpisodeNumber: m.EpisodeNumber, EpisodeEnd: m.EpisodeEnd},
			Request:              request, SeasonPack: source.PackGroup != "", Release: shorten(source.ReleaseTitle, 180),
		}
		switch status {
		case "import_failed", "client_failed":
			// Only local import diagnostics. Submission and delegation
			// messages can originate outside Discovery and are never copied.
			e.Detail = shorten(j.Display.Message, 240)
			e.Failure = true
		case "blocked", "needs_review", "automatic_retry", "stall_retry", "unavailable", "stalled", "retrying", "reconciling":
			e.Failure = true
		}
		if e.Failure && status != "retrying" && status != "reconciling" {
			if err := next.alertFailure(target, m, request, e); err != nil {
				return err
			}
		}
		seq++
		added = append(added, historyRecord{Sequence: seq, Target: target, Event: e})
		return nil
	}
	for i := range next.Requests {
		r := &next.Requests[i]
		m := r.Media
		if r.Season != nil {
			m.SeasonNumber = *r.Season
		}
		if err := record(r.ID, m, true); err != nil {
			return err
		}
	}
	for i := range next.Monitors {
		m := &next.Monitors[i]
		if err := record(m.ID, m.Media, false); err != nil {
			return err
		}
	}
	for i := range prior.Monitors {
		m := &prior.Monitors[i]
		if _, ok := next.Jobs[m.ID]; !ok {
			if err := record(m.ID, m.Media, false); err != nil {
				return err
			}
		}
	}
	if len(added) > 0 {
		// Copy before appending so failed writes cannot change committed history.
		keep := min(len(prior.History), max(0, historyLimit-len(added)))
		next.History = append(slices.Clone(prior.History[len(prior.History)-keep:]), added[max(0, len(added)-historyLimit):]...)
	}
	return nil
}

func (st state) requestMilestones(id string) []contract.FulfillmentMilestone {
	var out []contract.FulfillmentMilestone
	for i := len(st.History) - 1; i >= 0 && len(out) < 50; i-- {
		h := &st.History[i]
		if h.Event.Request && h.Target == id {
			out = append(out, h.Event.FulfillmentMilestone)
		}
	}
	slices.Reverse(out)
	return out
}

func (s *Service) fulfillmentHistory(query string, failures bool, limit int, pager *paging.Pager) contract.FulfillmentPage {
	search := parseMonitorSearch(query)
	s.mu.Lock()
	rows := s.state.History
	s.mu.Unlock()
	var match []*historyRecord
	for i := len(rows) - 1; i >= 0; i-- {
		h := &rows[i]
		e := &h.Event
		if failures && !e.Failure {
			continue
		}
		if query == "" || search.matches(monitorRecord{Media: e.Media}, strings.Join([]string{e.Release, e.Status, e.Detail}, " ")) {
			match = append(match, h)
		}
	}
	start, end := pager.Window(len(match), 0, limit, true, func(i int) paging.Key { return paging.Key{Rank: match[i].Sequence, ID: match[i].Event.ID} })
	out := contract.FulfillmentPage{Items: []contract.FulfillmentEvent{}, Total: len(match)}
	for _, h := range match[start:end] {
		out.Items = append(out.Items, h.Event)
	}
	return out
}
