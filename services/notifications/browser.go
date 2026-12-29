package notifications

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/notifications/contract"
)

type browserDevice struct {
	Member       string
	Registration contract.BrowserRegistration
}
type browserJob struct {
	Device, Event, Kind string
	Attempts            int
	Next                time.Time
}
type browserState struct {
	Private, Public string
	Devices         map[string]browserDevice
	Preferences     map[string]contract.BrowserPreferences
	Failures        map[string]string
	Queue           []browserJob
}

func (b browserState) clone() browserState {
	b.Devices = maps.Clone(b.Devices)
	b.Preferences = maps.Clone(b.Preferences)
	b.Failures = maps.Clone(b.Failures)
	b.Queue = slices.Clone(b.Queue)
	return b
}
func (b *browserState) enqueue(member string, event contract.Event, now time.Time) {
	if member == "" || !slices.Contains(b.Preferences[member].Events, event.Type) {
		return
	}
	for id, d := range b.Devices {
		if d.Member != member {
			continue
		}
		if len(b.Queue) >= maxQueue {
			b.failed(member, now)
			continue
		}
		b.Queue = append(b.Queue, browserJob{Device: id, Event: event.ID, Kind: event.Type, Next: now})
	}
}
func (b *browserState) failed(member string, now time.Time) {
	if b.Failures == nil {
		b.Failures = map[string]string{}
	}
	b.Failures[member] = timestamp(now)
}
func (s *Service) browser(member string) (contract.BrowserOverview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out contract.BrowserOverview
	if s.state.Browser.Public == "" {
		next := s.state.clone()
		priv, pub, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return out, failure(503, "Cannot configure browser alerts")
		}
		next.Browser.Private, next.Browser.Public = priv, pub
		if err := s.commit(next); err != nil {
			return out, err
		}
	}
	b := s.state.Browser
	out.BrowserPreferences = b.Preferences[member]
	out.PublicKey = b.Public
	out.LastFailure = b.Failures[member]
	out.Devices = []string{}
	if out.Events == nil {
		out.Events = []string{}
	}
	for id, d := range b.Devices {
		if d.Member == member {
			out.Devices = append(out.Devices, id)
		}
	}
	slices.Sort(out.Devices)
	for _, j := range b.Queue {
		if b.Devices[j.Device].Member == member {
			out.Pending++
		}
	}
	return out, nil
}
func (s *Service) preferences(member string, in contract.BrowserPreferences) error {
	if len(in.Events) > 0 && !validEvents(in.Events) {
		return failure(400, "Choose distinct request events")
	}
	for _, kind := range in.Events {
		if !strings.HasPrefix(kind, "request.") {
			return failure(400, "Only personal request alerts are available")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	b := &next.Browser
	if b.Preferences == nil {
		b.Preferences = map[string]contract.BrowserPreferences{}
	}
	old := b.Preferences[member]
	if slices.Equal(old.Events, in.Events) {
		return nil
	}
	if in.Revision != old.Revision {
		return failure(409, "Preferences changed. Refresh and try again.")
	}
	if old.Revision == 0 && len(b.Preferences) >= 5000 {
		return failure(409, "Preference storage is full")
	}
	in.Revision++
	b.Preferences[member] = in
	b.Queue = slices.DeleteFunc(b.Queue, func(j browserJob) bool {
		return b.Devices[j.Device].Member == member && !slices.Contains(in.Events, j.Kind)
	})
	return s.commit(next)
}

// Browser-supplied URLs may only point to supported push services.
// Never follow redirects, accept userinfo, custom ports or local endpoints.
func validRegistration(r contract.BrowserRegistration) bool {
	u, err := url.Parse(r.Endpoint)
	if err != nil || len(r.Endpoint) > 2048 || u.Scheme != "https" || u.User != nil || u.Fragment != "" || len(u.Path) < 2 {
		return false
	}
	switch u.Host {
	case "fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com", "notify.windows.com":
	default:
		if !strings.HasSuffix(u.Host, ".notify.windows.com") {
			return false
		}
	}
	auth, err := base64.RawURLEncoding.DecodeString(r.Auth)
	if err != nil || len(auth) != 16 {
		return false
	}
	key, err := base64.RawURLEncoding.DecodeString(r.P256dh)
	if err != nil {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(key)
	return err == nil
}
func (s *Service) device(member, id string, in *contract.BrowserRegistration) error {
	if !ident.ValidV7(id) || in != nil && !validRegistration(*in) {
		return failure(400, "Invalid or unsupported push subscription")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	b := &next.Browser
	old, exists := b.Devices[id]
	if exists && old.Member != member {
		return failure(404, "Browser not found")
	}
	if in == nil {
		if !exists {
			return nil
		}
		delete(b.Devices, id)
		b.Queue = slices.DeleteFunc(b.Queue, func(j browserJob) bool { return j.Device == id })
	} else {
		if exists && old.Registration == *in {
			return nil
		}
		if exists || b.Private == "" {
			return failure(409, "Refresh browser subscriptions first")
		}
		count := 0
		for _, d := range b.Devices {
			if d.Registration.Endpoint == in.Endpoint {
				return failure(409, "This browser is already subscribed")
			}
			if d.Member == member {
				count++
			}
		}
		if count >= 8 || len(b.Devices) >= 1000 {
			return failure(409, "Remove another browser first")
		}
		if b.Devices == nil {
			b.Devices = map[string]browserDevice{}
		}
		b.Devices[id] = browserDevice{Member: member, Registration: *in}
	}
	return s.commit(next)
}

func (s *Service) runBrowsers(ctx context.Context) {
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	contact := config.Env("CASK_WEB_PUSH_CONTACT", "")
	if !strings.HasPrefix(contact, "https://") && !strings.Contains(contact, "@") {
		contact = "admin@localhost.invalid"
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.sendBrowser(ctx, client, contact); err != nil && ctx.Err() == nil {
				slog.Warn("could not save browser delivery")
			}
		}
	}
}
func (s *Service) sendBrowser(ctx context.Context, client *http.Client, contact string) error {
	s.mu.Lock()
	b := s.state.Browser
	now := s.now().UTC()
	i := slices.IndexFunc(b.Queue, func(j browserJob) bool { return !now.Before(j.Next) })
	if i < 0 {
		s.mu.Unlock()
		return nil
	}
	job := b.Queue[i]
	device := b.Devices[job.Device]
	s.mu.Unlock()
	status := 0
	r := device.Registration
	if validRegistration(r) && slices.Contains(b.Preferences[device.Member].Events, job.Kind) {
		// Avoid exposing media titles or member identities on a lock screen.
		label, _, _ := message(contract.Event{Type: job.Kind})
		body, _ := json.Marshal(map[string]string{"title": label, "id": job.Event})
		sub := webpush.Subscription{Endpoint: r.Endpoint, Keys: webpush.Keys{Auth: r.Auth, P256dh: r.P256dh}}
		res, err := webpush.SendNotificationWithContext(ctx, body, &sub, &webpush.Options{HTTPClient: client, Subscriber: contact, TTL: 3600, VAPIDPublicKey: b.Public, VAPIDPrivateKey: b.Private})
		if err == nil {
			status = res.StatusCode
			res.Body.Close()
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	updated := &next.Browser
	i = slices.Index(updated.Queue, job)
	if i < 0 {
		return nil
	}
	updated.Queue = slices.Delete(updated.Queue, i, i+1)
	switch {
	case status >= 200 && status < 300:
	case status == 404 || status == 410:
		delete(updated.Devices, job.Device)
		updated.Queue = slices.DeleteFunc(updated.Queue, func(j browserJob) bool { return j.Device == job.Device })
		updated.failed(device.Member, now)
	case (status == 0 || status == 429 || status >= 500) && job.Attempts+1 < maxAttempts:
		job.Attempts++
		job.Next = now.Add(retryDelay(job.Attempts))
		updated.Queue = append(updated.Queue, job)
	default:
		updated.failed(device.Member, now)
	}
	return s.commit(next)
}
