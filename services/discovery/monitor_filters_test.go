package discovery

import (
	"strconv"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestFilterBeforePagination(t *testing.T) {
	s := Service{}
	s.state.Jobs = map[string]fulfillmentJob{}
	for i := 1; i <= 125; i++ {
		id := strconv.Itoa(i)
		m := monitorRecord{ID: id, Media: contract.Media{Kind: "series", Title: "Café No. 5", Year: "2026", SeasonNumber: 2, EpisodeNumber: i, ReleaseDate: "2020-01-01"}}
		j := fulfillmentJob{Rule: testMovieRule(), Display: contract.Fulfillment{Status: "available"}}
		if i > 50 {
			j.Display.Status = "import_failed"
		}
		if i == 112 {
			m.EpisodeName = "Last Call"
		}
		s.state.Monitors = append(s.state.Monitors, m)
		s.state.Jobs[id] = j
	}
	f := monitorFilter{kind: "series", status: "attention", query: "CAFÉ No. 5 2026 1080p"}
	got := s.monitors(50, 50, f)
	if got.MonitorCount != 125 || got.Total != 75 || len(got.Items) != 25 || got.Items[0].ID != "101" || got.Items[24].ID != "125" {
		t.Fatal("wrong page or count")
	}
	for query, id := range map[string]string{"S02E112": "112", "2x112": "112", "s2e112 call café": "112", "S02E12": "", "s02e11": "", "Café  last-call": "112", "S01E112": "", "2x0112": "112"} {
		f.query = query
		got := s.monitors(0, 50, f)
		if id == "" && got.Total != 0 || id != "" && (got.Total != 1 || len(got.Items) != 1 || got.Items[0].ID != id) {
			t.Errorf("unexpected result for %q, count %d", query, got.Total)
		}
	}
	f.kind = "movie"
	f.query = ""
	if s.monitors(0, 50, f).Total != 0 {
		t.Fatal("mixed types")
	}
	if s.monitors(0, 50, monitorFilter{}).Total != 125 {
		t.Fatal("lost unfiltered total")
	}
}

func TestMonitorFilters(t *testing.T) {
	for _, f := range []monitorFilter{{kind: "music"}, {status: "bad"}, {query: strings.Repeat("a", 121)}, {query: "bad\nquery"}} {
		if f.valid() {
			t.Error(f)
		}
	}
	for _, tt := range []struct{ date, status, want string }{
		{"", "monitoring", "upcoming"}, {"2026-01-01", "monitoring", "searching"}, {"2026-01-02", "monitoring", "upcoming"},
		{"", "blocked", "attention"}, {"", "needs_review", "attention"}, {"", "import_failed", "attention"},
		{"", "imported", "available"}, {"", "waiting", "active"}, {"", "cancelled", "paused"}, {"", "submitted", "submitted"},
	} {
		if got := monitorStatus(tt.date, tt.status, "2026-01-01"); got != tt.want || !(monitorFilter{status: got}).valid() {
			t.Fatal(tt, got)
		}
	}
}
