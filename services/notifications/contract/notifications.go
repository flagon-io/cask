// Package contract describes the private event boundary and public notification resources.
package contract

import "time"

// MediaEvent is the CloudEvents binary-mode data payload. It intentionally
// contains no user identifiers, emails, tokens, paths, or other private fields.
type MediaEvent struct {
	ID           string `json:"id" pattern:"^[a-f0-9]{32}$"`
	Title        string `json:"title" minLength:"1" maxLength:"1024"`
	Kind         string `json:"kind" enum:"movie,series"`
	TMDBID       int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Status       string `json:"status" enum:"pending,approved,declined,cancelled"`
	ApprovalMode string `json:"approval_mode,omitempty" enum:"manual,automatic"`
	Version      int    `json:"version" minimum:"1" maximum:"3"`
}

// Event is the durable outbox representation; metadata travels as ce-* headers.
type Event struct {
	Member  string     `json:"member,omitempty"` // internal routing only, never sent to providers
	ID      string     `json:"id"`
	Type    string     `json:"type"`
	Subject string     `json:"subject"`
	Time    time.Time  `json:"time"`
	Data    MediaEvent `json:"data"`
}
type DestinationConfig struct {
	Receiver       string   `json:"receiver,omitempty" maxLength:"40" doc:"Deployment-defined receiver name for Gotify or Webhook. Immutable."`
	SMTPUser       string   `json:"smtp_user,omitempty" maxLength:"254" writeOnly:"true"`
	Sender         string   `json:"sender,omitempty" maxLength:"254" writeOnly:"true" doc:"Verified sender email address."`
	SMTPHost       string   `json:"smtp_host,omitempty" enum:"smtp.gmail.com,smtp.mail.yahoo.com,smtp.mail.me.com,smtp.fastmail.com,smtp.sendgrid.net,smtp.mailgun.org,smtp-relay.brevo.com" doc:"Email only. Create a new destination to change servers."`
	SMTPMode       string   `json:"smtp_mode,omitempty" enum:"starttls,tls" doc:"Required STARTTLS on 587 or implicit TLS on 465."`
	Provider       string   `json:"provider,omitempty" enum:"discord,slack,telegram,ntfy,pushbullet,pushover,email,gotify,webhook" doc:"Defaults to Discord. Cannot be changed after creation."`
	MediaKind      string   `json:"media_kind,omitempty" enum:"movie,series" doc:"Only send requests for this media kind. Omit for both."`
	ApprovalFilter string   `json:"approval_filter,omitempty" enum:"manual,automatic" doc:"Restrict approval events only. Other subscribed events are unchanged."`
	Name           string   `json:"name" minLength:"1" maxLength:"100"`
	Enabled        bool     `json:"is_enabled"`
	Credential     string   `json:"credential,omitempty" maxLength:"256" writeOnly:"true" doc:"Gotify application token, webhook bearer token, SMTP password, Telegram bot token, ntfy.sh topic, Pushbullet access token or Pushover app token. Omit to retain."`
	Recipient      string   `json:"recipient,omitempty" maxLength:"254" writeOnly:"true" doc:"Email address, Telegram chat ID or Pushover user key. Omit to retain."`
	WebhookURL     string   `json:"webhook_url,omitempty" maxLength:"512" writeOnly:"true" doc:"Discord or Slack HTTPS webhook; required on creation, empty retains stored credential"`
	Events         []string `json:"events" minItems:"1" maxItems:"10" doc:"Request decisions and imports, release.matched, request.failed, monitor.failed, health.failed and health.restored."`
}

// DestinationInput is the internal mutation contract; the gateway translates HTTP preconditions.
type DestinationInput struct {
	DestinationConfig
	Revision int `json:"revision"`
}
type Destination struct {
	Receiver       string   `json:"receiver,omitempty" maxLength:"40" doc:"Deployment-defined receiver name for Gotify or Webhook. Immutable."`
	SMTPHost       string   `json:"smtp_host,omitempty" enum:"smtp.gmail.com,smtp.mail.yahoo.com,smtp.mail.me.com,smtp.fastmail.com,smtp.sendgrid.net,smtp.mailgun.org,smtp-relay.brevo.com" doc:"Email only. Create a new destination to change servers."`
	SMTPMode       string   `json:"smtp_mode,omitempty" enum:"starttls,tls" doc:"Required STARTTLS on 587 or implicit TLS on 465."`
	Provider       string   `json:"provider,omitempty" enum:"discord,slack,telegram,ntfy,pushbullet,pushover,email,gotify,webhook" doc:"Defaults to Discord. Cannot be changed after creation."`
	MediaKind      string   `json:"media_kind,omitempty" enum:"movie,series" doc:"Only send requests for this media kind. Omit for both."`
	ApprovalFilter string   `json:"approval_filter,omitempty" enum:"manual,automatic" doc:"Restrict approval events only. Other subscribed events are unchanged."`
	ID             string   `json:"id" format:"uuid"`
	Name           string   `json:"name"`
	Enabled        bool     `json:"is_enabled"`
	Events         []string `json:"events"`
	HasWebhook     bool     `json:"has_webhook"`
	Revision       int      `json:"revision"`
	CreatedAt      string   `json:"created_at" format:"date-time"`
}
type Delivery struct {
	CanReplay       bool   `json:"can_replay,omitempty"`
	ReplayOf        string `json:"replay_of,omitempty" format:"uuid"`
	ID              string `json:"id" format:"uuid"`
	DestinationID   string `json:"destination_id" format:"uuid"`
	DestinationName string `json:"destination_name"`
	EventID         string `json:"event_id" format:"uuid"`
	EventType       string `json:"event_type"`
	Title           string `json:"title"`
	Status          string `json:"status" enum:"queued,delivered,failed,cancelled"`
	Attempts        int    `json:"attempts"`
	Revision        int    `json:"revision"`
	CreatedAt       string `json:"created_at" format:"date-time"`
	UpdatedAt       string `json:"updated_at" format:"date-time"`
	NextAttemptAt   string `json:"next_attempt_at,omitempty" format:"date-time"`
	Error           string `json:"error,omitempty"`
	CanRetry        bool   `json:"can_retry"`
}
type NotificationReceiver struct {
	Name     string `json:"name"`
	Provider string `json:"provider" enum:"webhook,gotify"`
}
type NotificationOverview struct {
	Health       []ServiceCheck         `json:"health,omitempty"`
	Receivers    []NotificationReceiver `json:"receivers,omitempty"`
	Destinations []Destination          `json:"destinations"`
	Deliveries   []Delivery             `json:"deliveries"`
	QueuedCount  int                    `json:"queued_count"`
	FailedCount  int                    `json:"failed_count"`
}
type TestInput struct {
	DestinationID string `json:"destination_id" format:"uuid"`
}
type RetryInput struct {
	Revision int `json:"revision" minimum:"1"`
}
type Ack struct {
	Accepted bool `json:"accepted"`
}
