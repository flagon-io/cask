package adapter

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type sabRecord struct {
	ID         string          `json:"nzo_id"`
	Name       string          `json:"filename"`
	Status     string          `json:"status"`
	Percentage json.RawMessage `json:"percentage"`
	MB         json.RawMessage `json:"mb"`
	TimeLeft   string          `json:"timeleft"`
}

func scalarFloat(raw json.RawMessage) *float64 {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return nil
	}
	return &n
}
func scaled(raw json.RawMessage, multiplier float64) *int64 {
	n := scalarFloat(raw)
	if n == nil || *n*multiplier >= float64(math.MaxInt64) {
		return nil
	}
	v := int64(*n * multiplier)
	return &v
}
func sabState(v string) string {
	switch strings.ToLower(v) {
	case "downloading", "fetching":
		return "downloading"
	case "queued", "waiting", "grabbing":
		return "queued"
	case "paused":
		return "paused"
	case "verifying", "repairing", "extracting":
		return "checking"
	case "completed":
		return "completed"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}
func timeLeft(v string) *int64 {
	parts := strings.Split(v, ":")
	if len(parts) != 3 {
		return nil
	}
	var total int64
	for _, p := range parts {
		n := number(p)
		if n == nil || *n > 2400000 {
			return nil
		}
		total = total*60 + *n
	}
	return eta(&total)
}
func (s *sabAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	u := endpoint(c)
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/api") {
		u = u.JoinPath("api")
	}
	u.RawQuery = url.Values{"mode": {"queue"}, "output": {"json"}, "apikey": {c.Secret}, "start": {"0"}, "limit": {strconv.Itoa(maxTransfers + 1)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, errUpstream
	}
	b, _, err := s.read(req)
	if err != nil {
		return nil, false, err
	}
	var response struct {
		Queue *struct {
			Slots  []sabRecord `json:"slots"`
			Total  *int        `json:"noofslots_total"`
			Paused bool        `json:"paused"`
		} `json:"queue"`
	}
	if json.Unmarshal(b, &response) != nil || response.Queue == nil || response.Queue.Slots == nil {
		return nil, false, errUpstream
	}
	items := []Transfer{}
	seen := map[string]bool{}
	for _, r := range response.Queue.Slots {
		if r.ID == "" || r.Name == "" || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		p := scalarFloat(r.Percentage)
		if p != nil {
			*p /= 100
		}
		state := sabState(r.Status)
		if response.Queue.Paused && (state == "downloading" || state == "queued") {
			state = "paused"
		}
		// SAB exposes queue aggregate speed, not a trustworthy per-job rate.
		items = append(items, observed("usenet", r.ID, r.Name, state, p, scaled(r.MB, 1024*1024), nil, timeLeft(r.TimeLeft)))
		if len(items) == maxTransfers {
			break
		}
	}
	truncated := len(response.Queue.Slots) > maxTransfers || response.Queue.Total != nil && *response.Queue.Total > maxTransfers
	return items, truncated, nil
}
