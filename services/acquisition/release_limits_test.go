package acquisition

import (
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
	"testing"
	"time"
)

func TestReleaseAge(t *testing.T) {
	now := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{TorrentDelay: 30, UsenetDelay: 10}}
	r := adapter.Release{Protocol: "torrent", PublishedAt: now.Add(-10 * time.Minute).Format(time.RFC3339)}
	if why, at := releaseAge(rule, r, now); why != "delayed" || !at.Equal(now.Add(20*time.Minute)) {
		t.Fatal(why, at)
	}
	r.Protocol = "usenet"
	if why, _ := releaseAge(rule, r, now); why != "" {
		t.Fatal(why)
	}
	for _, date := range []string{"", "bad", now.Add(time.Second).Format(time.RFC3339)} {
		r.PublishedAt = date
		if why, _ := releaseAge(rule, r, now); why != "unknown_age" {
			t.Fatal(date, why)
		}
	}
	rule.UsenetDelay = 0
	if why, _ := releaseAge(rule, r, now); why != "" {
		t.Fatal(why)
	}
}

func TestRuntimeSize(t *testing.T) {
	rule := &contract.MovieRule{QualityLimits: contract.QualityLimits{Quality: "1080p", MinSeeders: 1, MinMiB: 100, MaxGiB: 4, MinPerMinute: 5, MaxPerMinute: 20}}
	q := contract.MovieSearch{TMDBID: 1, Quality: "1080p", Rule: rule, RuntimeMinutes: 100}
	for size, want := range map[int64]string{99 << 20: "size", 500<<20 - 1: "runtime_size", 500 << 20: "", 2000 << 20: "", 2000<<20 + 1: "runtime_size", 5 << 30: "size"} {
		if got := rejectMetadata(q, adapter.Release{SizeBytes: &size}); got != want {
			t.Errorf("%d got %s want %s", size, got, want)
		}
	}
	q.RuntimeMinutes = 0
	size := int64(1 << 30)
	if why := rejectMetadata(q, adapter.Release{SizeBytes: &size}); why != "runtime" {
		t.Fatal(why)
	}
	for _, change := range []func(*contract.QualityLimits){
		func(l *contract.QualityLimits) { l.MaxPerMinute = 4 }, func(l *contract.QualityLimits) { l.MinPerMinute = -1 }, func(l *contract.QualityLimits) { l.MaxPerMinute = 1025 }, func(l *contract.QualityLimits) { l.TorrentDelay = 10081 }, func(l *contract.QualityLimits) { l.UsenetDelay = -1 },
	} {
		l := rule.QualityLimits
		change(&l)
		if l.Valid() {
			t.Fatal("accepted invalid limits")
		}
	}
}
