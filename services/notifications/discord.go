package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/notifications/contract"
)

var webhookPath = regexp.MustCompile(`^/api/webhooks/[0-9]{17,20}/[A-Za-z0-9_-]{20,200}$`)

// Never accept an arbitrary webhook host: the URL contains a bearer secret.
// Only Discord's canonical HTTPS URL is valid, with no query, port, fragment,
// userinfo or encoded path. Redirects and proxy environment variables are off.
func validWebhook(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "discord.com" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.RawPath == "" && webhookPath.MatchString(u.Path) && len(raw) <= 512
}

type deliveryClient struct {
	targets map[string]receiver
	client  *http.Client
	fixture *url.URL // operator-only fixture transport; never exposed to public API
}

func newDeliveryClient(fixture string) (deliveryClient, error) {
	d := deliveryClient{client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 5 * time.Second, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second,
	}}}
	if fixture != "" {
		u, err := url.Parse(fixture)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return d, failure(400, "Invalid Discord fixture URL")
		}
		d.fixture = u
	}
	return d, nil
}

type outcome struct {
	message string
	retry   bool
	pause   time.Duration
	global  bool
	invalid bool
}

func durationSeconds(raw string) time.Duration {
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n <= 0 {
		return 0
	}
	// A longer explicit Retry-After is honored within a bounded maximum
	// (beyond one day the delivery is dead-lettered rather than sent early).
	if n > 86400 {
		return 25 * time.Hour
	}
	return time.Duration(math.Ceil(n*1000)) * time.Millisecond
}
func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
func (d deliveryClient) send(ctx context.Context, webhook string, event contract.Event) outcome {
	if !validWebhook(webhook) {
		return outcome{message: "Invalid Discord webhook", invalid: true}
	}
	u, _ := url.Parse(webhook)
	if d.fixture != nil {
		u = d.fixture.JoinPath(strings.TrimPrefix(u.Path, "/"))
	}
	q := u.Query()
	q.Set("wait", "true")
	u.RawQuery = q.Encode()
	title, details, color := message(event)
	// No pings, links containing private values, or response content in logs/history.
	body := map[string]any{"username": "Cask", "allowed_mentions": map[string]any{"parse": []string{}},
		"embeds": []any{map[string]any{"title": title, "description": truncate(details, 1000), "color": color, "timestamp": event.Time.UTC().Format(time.RFC3339Nano), "footer": map[string]string{"text": "Event " + event.ID}}}}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(b))
	if err != nil {
		return outcome{message: "Could not build Discord request"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Cask (https://github.com/flagon-io/cask)")
	res, err := d.client.Do(req)
	if err != nil {
		return outcome{message: "Discord connection failed or timed out", retry: true}
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		pause := time.Duration(0)
		if res.Header.Get("X-RateLimit-Remaining") == "0" {
			pause = durationSeconds(res.Header.Get("X-RateLimit-Reset-After"))
		}
		return outcome{pause: pause}
	}
	if res.StatusCode == 429 {
		var data struct {
			RetryAfter float64 `json:"retry_after"`
			Global     bool    `json:"global"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&data)
		pause := maxDuration(durationSeconds(res.Header.Get("Retry-After")), durationSeconds(strconv.FormatFloat(data.RetryAfter, 'f', -1, 64)))
		return outcome{message: "Discord rate limit", retry: true, pause: pause, global: data.Global || res.Header.Get("X-RateLimit-Global") == "true"}
	}
	if res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 404 {
		return outcome{message: "Discord webhook rejected or removed", invalid: true}
	}
	if res.StatusCode >= 500 {
		return outcome{message: "Discord temporarily unavailable", retry: true}
	}
	return outcome{message: "Discord rejected the message"}
}

func message(event contract.Event) (string, string, int) {
	title := map[string]string{"request.failed": "Request needs attention", "monitor.failed": "Monitor needs attention", "release.matched": "Release announcement matched", "health.failed": "Service unavailable", "health.restored": "Service restored", "request.submitted": "Media requested", "request.approved": "Request approved", "request.declined": "Request declined", "request.cancelled": "Request cancelled", "request.imported": "Movie imported", "notification.test": "Cask notification test"}[event.Type]
	details := event.Data.Title
	if event.Type == "notification.test" {
		details = "Your Cask notification destination is working."
	}
	color := 0x9ece90
	if strings.HasSuffix(event.Type, ".failed") || event.Type == "request.declined" || event.Type == "request.cancelled" {
		color = 0xd5a66d
	}
	if event.Type == "request.approved" && event.Data.ApprovalMode == "automatic" {
		title = "Request automatically approved"
	}
	return title, details, color
}
