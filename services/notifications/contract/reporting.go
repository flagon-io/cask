package contract

import (
	"crypto/sha256"
	"fmt"
)

// The routing key travels only between authenticated services. It must never
// appear in CloudEvent data or destination payloads.
func MemberKey(subject string) string {
	if subject == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("cask:notifications:"+subject)))
}

type ServiceCheck struct {
	Service      string `json:"service"`
	Healthy      bool   `json:"healthy"`
	At           string `json:"at" format:"date-time"`
	Milliseconds int64  `json:"milliseconds"`
}

type ReplayInput struct {
	DeliveryID string `json:"delivery_id" format:"uuid"`
	Revision   int    `json:"revision" minimum:"1"`
}

type BrowserPreferences struct {
	Revision int      `json:"revision" minimum:"0"`
	Events   []string `json:"events" maxItems:"6" nullable:"false" doc:"Only events for your own requests. An empty list disables all alerts."`
}
type BrowserOverview struct {
	BrowserPreferences
	PublicKey   string   `json:"public_key"`
	Devices     []string `json:"devices" nullable:"false"`
	Pending     int      `json:"pending"`
	LastFailure string   `json:"last_failure,omitempty" format:"date-time"`
}
type BrowserRegistration struct {
	Endpoint string `json:"endpoint" writeOnly:"true" maxLength:"2048"`
	Auth     string `json:"auth" writeOnly:"true" maxLength:"64"`
	P256dh   string `json:"p256dh" writeOnly:"true" maxLength:"128"`
}
