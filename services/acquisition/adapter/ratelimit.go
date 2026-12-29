package adapter

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RateLimit carries only a bounded retry time, never a raw upstream header.
type RateLimit struct{ Until time.Time }

func (r *RateLimit) Error() string {
	return "Indexer rate limit reached. Retry after " + r.Until.UTC().Format(time.RFC3339) + "."
}

func retryTime(now time.Time, header string) time.Time {
	value := strings.TrimSpace(header)
	delay := time.Minute
	if n, err := strconv.ParseUint(value, 10, 64); err == nil {
		delay = time.Duration(min(n, 86400)) * time.Second
	} else if t, err := http.ParseTime(value); err == nil {
		delay = t.Sub(now)
	}
	return now.Add(min(24*time.Hour, max(time.Second, delay)))
}

func (s *indexerAdapter) readIndexer(c Connection, req *http.Request) ([]byte, error) {
	if c.RSSCookie != "" {
		if s.definition.ID != TorrentRSS || !allowRSSCookie(c, req) {
			return nil, errCredentials
		}
		req.Header.Set("Cookie", c.RSSCookie)
	}
	b, res, err := s.read(req)
	if res != nil && res.StatusCode == http.StatusTooManyRequests {
		return nil, &RateLimit{Until: retryTime(time.Now(), res.Header.Get("Retry-After"))}
	}
	return b, err
}
