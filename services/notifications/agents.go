package notifications

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/notifications/contract"
)

var (
	slackURL        = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Z0-9]{5,32}/[A-Z0-9]{5,32}/[a-zA-Z0-9_-]{16,128}$`)
	telegramToken   = regexp.MustCompile(`^[0-9]{5,16}:[a-zA-Z0-9_-]{25,80}$`)
	chatID          = regexp.MustCompile(`^-?[1-9][0-9]{0,18}$`)
	topic           = regexp.MustCompile(`^[a-zA-Z0-9_-]{12,64}$`)
	pushbulletToken = regexp.MustCompile(`^[a-zA-Z0-9._-]{16,256}$`)
	pushoverKey     = regexp.MustCompile(`^[a-zA-Z0-9]{30}$`)
)

func validAgent(provider, secret, to string) bool {
	switch provider {
	case "discord":
		return validWebhook(secret) && to == ""
	case "slack":
		return slackURL.MatchString(secret) && to == ""
	case "telegram":
		return telegramToken.MatchString(secret) && chatID.MatchString(to)
	case "ntfy":
		return topic.MatchString(secret) && to == ""
	case "pushbullet":
		return pushbulletToken.MatchString(secret) && to == ""
	case "pushover":
		return pushoverKey.MatchString(secret) && pushoverKey.MatchString(to)
	}
	return false
}

// Only fixed provider hosts receive credentials. Never include upstream
// errors, URLs or response bodies in user-visible delivery history.
func (d deliveryClient) dispatch(ctx context.Context, dest destination, e contract.Event) outcome {
	key := dest.Webhook
	if !dest.validEndpoint() {
		return outcome{message: "Invalid credentials", invalid: true}
	}
	if !d.permits(dest) {
		return outcome{message: "Receiver removed or changed. Recreate this destination.", invalid: true}
	}
	if dest.Provider == "email" {
		if d.fixture != nil {
			return outcome{message: "Email delivery disabled in fixture mode"}
		}
		return sendEmail(ctx, dest, e)
	}
	if dest.Provider == "discord" {
		return d.send(ctx, key, e)
	}
	title, details, _ := message(e)
	details = truncate(details, 1000)
	text := title + " · " + details
	var endpoint string
	var body any
	switch dest.Provider {
	case "gotify":
		endpoint = dest.TargetURL
		body = map[string]any{"title": title, "message": details, "priority": 5}
	case "webhook":
		endpoint = dest.TargetURL
		body = e.Data
		if e.Type == "notification.test" || strings.HasPrefix(e.Type, "health.") {
			body = map[string]string{"title": details}
		}
	case "slack":
		endpoint = key
		safe := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
		body = map[string]any{"text": safe, "mrkdwn": false, "unfurl_links": false, "unfurl_media": false}
	case "telegram":
		endpoint = "https://api.telegram.org/bot" + key + "/sendMessage"
		body = map[string]any{"chat_id": dest.Recipient, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}
	case "ntfy":
		endpoint = "https://ntfy.sh/"
		body = map[string]string{"topic": key, "title": title, "message": details}
	case "pushbullet":
		endpoint = "https://api.pushbullet.com/v2/pushes"
		body = map[string]string{"type": "note", "title": title, "body": details}
	case "pushover":
		endpoint = "https://api.pushover.net/1/messages.json"
		body = map[string]string{"token": key, "user": dest.Recipient, "title": title, "message": details}
	}
	if d.fixture != nil {
		u, _ := url.Parse(endpoint)
		endpoint = d.fixture.JoinPath(u.Path).String()
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return outcome{message: "Could not build notification"}
	}
	req.Header.Set("Content-Type", "application/json")
	if dest.Provider == "gotify" {
		req.Header.Set("X-Gotify-Key", key)
	}
	if dest.Provider == "webhook" {
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Ce-Specversion", "1.0")
		req.Header.Set("Ce-Source", "/discovery")
		if strings.HasPrefix(e.Type, "health.") {
			req.Header.Set("Ce-Source", "/notifications")
		}
		req.Header.Set("Ce-Id", e.ID)
		req.Header.Set("Ce-Type", e.Type)
		req.Header.Set("Ce-Time", e.Time.UTC().Format(time.RFC3339Nano))
		if e.Subject != "" {
			req.Header.Set("Ce-Subject", e.Subject)
		}
	}
	if dest.Provider == "pushbullet" {
		req.Header.Set("Access-Token", key)
	}
	res, err := d.client.Do(req)
	if err != nil {
		return outcome{message: "Provider connection failed or timed out", retry: true}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return outcome{}
	case res.StatusCode == 429:
		pause := durationSeconds(res.Header.Get("Retry-After"))
		if dest.Provider == "telegram" {
			var v struct {
				Parameters struct {
					Retry int `json:"retry_after"`
				} `json:"parameters"`
			}
			_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&v)
			if v.Parameters.Retry > 0 {
				pause = maxDuration(pause, time.Duration(min(v.Parameters.Retry, 90000))*time.Second)
			}
		}
		return outcome{message: "Provider rate limit", retry: true, pause: pause}
	case res.StatusCode >= 500 || res.StatusCode == 408:
		return outcome{message: "Provider unavailable", retry: true}
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 404:
		return outcome{message: "Check destination credentials", invalid: true}
	}
	return outcome{message: "Provider rejected the message"}
}
