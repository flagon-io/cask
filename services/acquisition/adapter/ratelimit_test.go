package adapter

import (
	"net/http"
	"testing"
	"time"
)

func TestIndexerRetryTime(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for header, delay := range map[string]time.Duration{
		" 120 ": 2 * time.Minute,
		now.Add(15 * time.Minute).Format(http.TimeFormat): 15 * time.Minute,
		now.Add(-5 * time.Minute).Format(http.TimeFormat): time.Second,
		"18446744073709551615":                            24 * time.Hour,
		"0":                                               time.Second,
		"":                                                time.Minute,
		"invalid":                                         time.Minute,
	} {
		if got := retryTime(now, header).Sub(now); got != delay {
			t.Errorf("%q: got %s, want %s", header, got, delay)
		}
	}
}
