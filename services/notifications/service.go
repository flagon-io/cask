// Package notifications owns notification subscriptions, receipt deduplication,
// delivery scheduling and history. It never reads discovery's database.
package notifications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/notifications/contract"
)

const (
	maxDestinations = 16
	maxReceipts     = 25000 // Up to 20,000 request events plus notification tests.
	maxQueue        = 2000
	maxHistory      = 250
	maxState        = 16 << 20
	maxAttempts     = 7
)

var eventTypes = []string{"request.submitted", "request.approved", "request.declined", "request.cancelled", "request.imported", "request.failed", "monitor.failed", "release.matched", "health.failed", "health.restored"}

type serviceError struct {
	status  int
	message string
}

func (e serviceError) Error() string           { return e.message }
func failure(status int, message string) error { return serviceError{status, message} }

type destination struct {
	TargetURL string `json:"target_url,omitempty"`
	SMTPUser  string `json:"smtp_user,omitempty"`
	Sender    string `json:"sender,omitempty"`
	contract.Destination
	Recipient   string    `json:"recipient,omitempty"`
	Webhook     string    `json:"webhook"`
	ActiveSince time.Time `json:"active_since"`
	PausedUntil time.Time `json:"paused_until"`
}
type job struct {
	contract.Delivery
	Event               contract.Event `json:"event"`
	DestinationRevision int            `json:"destination_revision"`
	Next                time.Time      `json:"next"`
}
type state struct {
	Health       []contract.ServiceCheck `json:"health,omitempty"`
	Browser      browserState            `json:"browser,omitempty"`
	Destinations []destination           `json:"destinations"`
	Jobs         []job                   `json:"jobs"`
	Receipts     map[string]string       `json:"receipts"`
	GlobalPause  time.Time               `json:"global_pause"`
}

func (v state) clone() state {
	v.Browser = v.Browser.clone()
	v.Destinations = slices.Clone(v.Destinations)
	v.Jobs = slices.Clone(v.Jobs)
	receipts := make(map[string]string, len(v.Receipts))
	for k, x := range v.Receipts {
		receipts[k] = x
	}
	v.Receipts = receipts
	return v
}

type Service struct {
	mu     sync.Mutex
	path   string
	state  state
	client deliveryClient
	now    func() time.Time
}

func Open(path, fixture string) (*Service, error) {
	return OpenWithReceivers(path, fixture, "")
}
func OpenWithReceivers(path, fixture, raw string) (*Service, error) {
	d, err := newDeliveryClient(fixture)
	if err != nil {
		return nil, err
	}
	d.targets, err = parseReceivers(raw)
	if err != nil {
		return nil, err
	}
	s := &Service{path: path, state: state{Destinations: []destination{}, Jobs: []job{}, Receipts: map[string]string{}}, client: d, now: time.Now}
	if path == "" {
		return s, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, errors.New("Cannot read notification state")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxState+1))
	if err != nil || len(b) > maxState || json.Unmarshal(b, &s.state) != nil || s.state.Receipts == nil || len(s.state.Receipts) > maxReceipts || len(s.state.Destinations) > maxDestinations || len(s.state.Jobs) > maxQueue+maxHistory {
		return nil, errors.New("Invalid notification state")
	}
	for i := range s.state.Destinations {
		d := &s.state.Destinations[i]
		if d.Provider == "" {
			d.Provider = "discord"
		}
		if !ident.ValidV7(d.ID) || !d.validEndpoint() || d.Revision < 1 || !validEvents(d.Events) || !validFilters(d.MediaKind, d.ApprovalFilter, d.Events) {
			return nil, errors.New("Invalid saved notification destination")
		}
	}
	return s, nil
}
func (s *Service) commit(next state) error {
	// Preserve all pending jobs; retain the latest terminal history.
	finished := 0
	for i := len(next.Jobs) - 1; i >= 0; i-- {
		if next.Jobs[i].Status != "queued" {
			finished++
			if finished > maxHistory {
				next.Jobs = slices.Delete(next.Jobs, i, i+1)
			}
		}
	}
	if s.path != "" {
		data, err := json.Marshal(next)
		if err != nil || len(data) > maxState {
			return failure(503, "Notification state exceeds storage limit")
		}
		dir := filepath.Dir(s.path)
		if os.MkdirAll(dir, 0700) != nil {
			return failure(503, "Could not persist notification state")
		}
		f, err := os.CreateTemp(dir, ".notifications-*")
		if err != nil {
			return failure(503, "Could not persist notification state")
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil || closeErr != nil || os.Rename(f.Name(), s.path) != nil {
			return failure(503, "Could not persist notification state")
		}
	}
	s.state = next
	return nil
}
func timestamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func validEvents(v []string) bool {
	if len(v) < 1 || len(v) > len(eventTypes) {
		return false
	}
	seen := map[string]bool{}
	for _, e := range v {
		if !slices.Contains(eventTypes, e) || seen[e] {
			return false
		}
		seen[e] = true
	}
	return true
}
func findDestination(v state, id string) int {
	return slices.IndexFunc(v.Destinations, func(d destination) bool { return d.ID == id })
}
func findJob(v state, id string) int {
	return slices.IndexFunc(v.Jobs, func(j job) bool { return j.ID == id })
}
func pending(v state) int {
	n := 0
	for _, j := range v.Jobs {
		if j.Status == "queued" {
			n++
		}
	}
	return n
}
func (s *Service) Overview() contract.NotificationOverview {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.NotificationOverview{Health: slices.Clone(s.state.Health), Receivers: s.client.receivers(), Destinations: []contract.Destination{}, Deliveries: []contract.Delivery{}}
	for _, d := range s.state.Destinations {
		out.Destinations = append(out.Destinations, d.Destination)
	}
	for i := len(s.state.Jobs) - 1; i >= 0; i-- {
		j := s.state.Jobs[i]
		if j.Status == "queued" {
			out.QueuedCount++
			j.NextAttemptAt = timestamp(j.Next)
		}
		if j.Status == "failed" {
			out.FailedCount++
			di := findDestination(s.state, j.DestinationID)
			j.CanRetry = di >= 0 && s.state.Destinations[di].Enabled && s.state.Destinations[di].Revision == j.DestinationRevision
		}
		j.CanReplay = canReplay(s.state, j)
		if len(out.Deliveries) < maxHistory {
			out.Deliveries = append(out.Deliveries, j.Delivery)
		}
	}
	return out
}
func validFilters(kind, approval string, events []string) bool {
	if kind != "" && kind != "movie" && kind != "series" {
		return false
	}
	return approval == "" || (approval == "automatic" || approval == "manual") && slices.Contains(events, "request.approved")
}

func (d destination) accepts(e contract.Event) bool {
	if !d.Enabled || e.Time.Before(d.ActiveSince) || !slices.Contains(d.Events, e.Type) {
		return false
	}
	if d.MediaKind != "" && e.Data.Kind != "" && d.MediaKind != e.Data.Kind {
		return false
	}
	return e.Type != "request.approved" || d.ApprovalFilter == "" || d.ApprovalFilter == e.Data.ApprovalMode
}

func (s *Service) Save(id string, in contract.DestinationInput) (contract.Destination, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !ident.ValidV7(id) || in.Name == "" || len(in.Name) > 100 || !validEvents(in.Events) || !validFilters(in.MediaKind, in.ApprovalFilter, in.Events) {
		return contract.Destination{}, failure(422, "Choose a name and valid request events")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	i := findDestination(next, id)
	if in.Provider == "" {
		in.Provider = "discord"
	}
	hook := in.Provider == "discord" || in.Provider == "slack"
	if hook && in.Credential != "" || !hook && in.WebhookURL != "" {
		return contract.Destination{}, failure(422, "Unexpected credential type")
	}
	secret := in.Credential
	if hook {
		secret = in.WebhookURL
	}
	target := s.client.targets[in.Receiver]
	if i >= 0 {
		old := next.Destinations[i]
		if old.Receiver != in.Receiver || old.TargetURL != target.URL {
			return contract.Destination{}, failure(422, "Receiver changed. Create a new destination with a fresh token.")
		}
		if old.Provider != in.Provider {
			return contract.Destination{}, failure(422, "Create a new destination to change provider")
		}
		if old.SMTPHost != in.SMTPHost {
			return contract.Destination{}, failure(422, "Create a new destination to change SMTP servers")
		}
		if in.SMTPUser == "" {
			in.SMTPUser = old.SMTPUser
		}
		if in.Sender == "" {
			in.Sender = old.Sender
		}
		if secret == "" && in.SMTPUser != old.SMTPUser {
			return contract.Destination{}, failure(422, "Enter a new password when changing the username")
		}
		if secret == "" {
			secret = old.Webhook
		}
		if in.Recipient == "" {
			in.Recipient = old.Recipient
		}
	}
	endpoint := destination{TargetURL: target.URL, Destination: contract.Destination{Receiver: in.Receiver, Provider: in.Provider, SMTPHost: in.SMTPHost, SMTPMode: in.SMTPMode}, SMTPUser: in.SMTPUser, Sender: in.Sender, Webhook: secret, Recipient: in.Recipient}
	if !endpoint.validEndpoint() || !s.client.permits(endpoint) {
		return contract.Destination{}, failure(422, "Check the credentials and recipient for this provider")
	}
	for _, other := range next.Destinations {
		if other.ID != id && other.Provider == in.Provider && other.TargetURL == target.URL && other.Recipient == in.Recipient && (other.Webhook == secret || in.Provider == "email") {
			return contract.Destination{}, failure(409, "This destination is already configured")
		}
	}
	now := s.now().UTC()
	if i < 0 {
		if in.Revision != 0 {
			return contract.Destination{}, failure(412, "Destination no longer exists")
		}
		if len(next.Destinations) >= maxDestinations {
			return contract.Destination{}, failure(409, "Maximum notification destinations reached")
		}
		d := endpoint
		d.Destination = contract.Destination{Receiver: in.Receiver, SMTPHost: in.SMTPHost, SMTPMode: in.SMTPMode, Provider: in.Provider, MediaKind: in.MediaKind, ApprovalFilter: in.ApprovalFilter, ID: id, Name: in.Name, Enabled: in.Enabled, Events: slices.Clone(in.Events), HasWebhook: hook, Revision: 1, CreatedAt: timestamp(now)}
		d.ActiveSince = now
		next.Destinations = append(next.Destinations, d)
		return d.Destination, s.commit(next)
	}
	d := next.Destinations[i]
	if in.Revision == 0 {
		return contract.Destination{}, failure(412, "Destination already exists")
	}
	if in.Revision != d.Revision {
		return contract.Destination{}, failure(412, "Destination changed. Reload before editing.")
	}
	// Idempotent identical update does not revise or cancel deliveries.
	if d.SMTPUser == in.SMTPUser && d.Sender == in.Sender && d.SMTPMode == in.SMTPMode && d.MediaKind == in.MediaKind && d.ApprovalFilter == in.ApprovalFilter && d.Name == in.Name && d.Enabled == in.Enabled && d.Webhook == secret && d.Recipient == in.Recipient && slices.Equal(d.Events, in.Events) {
		return d.Destination, nil
	}
	d.MediaKind, d.ApprovalFilter = in.MediaKind, in.ApprovalFilter
	d.Name = in.Name
	d.Enabled = in.Enabled
	d.Events = slices.Clone(in.Events)
	d.SMTPUser, d.Sender, d.SMTPMode = in.SMTPUser, in.Sender, in.SMTPMode
	d.Webhook, d.Recipient = secret, in.Recipient
	d.Revision++
	d.ActiveSince = now
	d.PausedUntil = time.Time{}
	next.Destinations[i] = d
	cancelJobs(&next, id, now, "Destination configuration changed")
	return d.Destination, s.commit(next)
}
func cancelJobs(v *state, id string, now time.Time, reason string) {
	for i, j := range v.Jobs {
		if j.DestinationID == id && j.Status == "queued" {
			j.Status = "cancelled"
			j.Error = reason
			j.UpdatedAt = timestamp(now)
			j.Revision++
			v.Jobs[i] = j
		}
	}
}
func (s *Service) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	i := findDestination(next, id)
	if i < 0 {
		return nil
	}
	next.Destinations = slices.Delete(next.Destinations, i, i+1)
	cancelJobs(&next, id, s.now(), "Destination removed")
	return s.commit(next)
}
func eventHash(event contract.Event) string {
	b, _ := json.Marshal(event)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func newJob(d destination, event contract.Event, now time.Time) (job, error) {
	id, err := ident.NewV7()
	if err != nil {
		return job{}, failure(503, "Could not create delivery")
	}
	return job{Delivery: contract.Delivery{ID: id, DestinationID: d.ID, DestinationName: d.Name, EventID: event.ID, EventType: event.Type, Title: event.Data.Title, Status: "queued", Revision: 1, CreatedAt: timestamp(now), UpdatedAt: timestamp(now)}, Event: event, DestinationRevision: d.Revision, Next: now}, nil
}
func validEvent(e contract.Event) bool {
	d := e.Data
	if e.Type == "monitor.failed" || e.Type == "release.matched" {
		status := "failed"
		if e.Type == "release.matched" {
			status = "matched"
		}
		return ident.ValidV7(e.ID) && ident.ValidV7(d.ID) && e.Subject == d.ID && !e.Time.IsZero() && len(d.Title) > 0 && len(d.Title) <= 1024 && (d.Kind == "movie" || d.Kind == "series") && d.TMDBID > 0 && d.TMDBID <= 2147483647 && d.Status == status && d.Version == 1
	}
	if !ident.ValidV7(e.ID) || !slices.Contains(eventTypes, e.Type) || strings.HasPrefix(e.Type, "health.") || e.Time.IsZero() || e.Subject != d.ID || len(d.ID) != 32 || len(d.Title) == 0 || len(d.Title) > 1024 || (d.Kind != "movie" && d.Kind != "series") || d.TMDBID < 1 || d.TMDBID > 2147483647 || d.Version < 1 || d.Version > 3 {
		return false
	}
	if _, err := hex.DecodeString(d.ID); err != nil {
		return false
	}
	if e.Type == "request.imported" && (d.Kind != "movie" || d.Version > 2) {
		return false
	}
	want := map[string]string{"request.submitted": "pending", "request.approved": "approved", "request.declined": "declined", "request.cancelled": "cancelled", "request.failed": "approved", "request.imported": "approved"}[e.Type]
	return d.Status == want && (d.ApprovalMode == "" || d.ApprovalMode == "manual" || d.ApprovalMode == "automatic")
}
func (s *Service) Ingest(e contract.Event) error { return s.ingest(e, "") }
func (s *Service) ingest(e contract.Event, member string) error {
	if !validEvent(e) {
		return failure(400, "Invalid request event")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	hash := eventHash(e)
	if old, ok := s.state.Receipts[e.ID]; ok {
		if old != hash {
			return failure(409, "Event ID already used for different data")
		}
		return nil
	}
	next := s.state.clone()
	if len(next.Receipts) >= maxReceipts {
		return failure(503, "Notification receipt limit reached")
	}
	if err := s.enqueue(&next, e); err != nil {
		return err
	}
	next.Browser.enqueue(member, e, s.now().UTC())
	next.Receipts[e.ID] = hash
	return s.commit(next)
}

func (s *Service) enqueue(next *state, e contract.Event) error {
	var jobs []job
	now := s.now().UTC()
	for _, d := range next.Destinations {
		if d.accepts(e) {
			j, err := newJob(d, e, now)
			if err != nil {
				return err
			}
			jobs = append(jobs, j)
		}
	}
	if pending(*next)+len(jobs) > maxQueue {
		return failure(503, "Notification queue is full")
	}
	next.Jobs = append(next.Jobs, jobs...)
	return nil
}
func (s *Service) Test(id, destinationID string) error {
	if !ident.ValidV7(id) || !ident.ValidV7(destinationID) {
		return failure(400, "Invalid test ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	receipt := "test:" + destinationID
	if old, ok := s.state.Receipts[id]; ok {
		if old != receipt {
			return failure(409, "Test ID already used")
		}
		return nil
	}
	next := s.state.clone()
	i := findDestination(next, destinationID)
	if i < 0 {
		return failure(404, "Destination not found")
	}
	d := next.Destinations[i]
	if !d.Enabled {
		return failure(409, "Enable the destination before testing")
	}
	if len(next.Receipts) >= maxReceipts || pending(next) >= maxQueue {
		return failure(503, "Notification queue is full")
	}
	now := s.now().UTC()
	j, err := newJob(d, contract.Event{ID: id, Type: "notification.test", Time: now, Data: contract.MediaEvent{Title: "Test message"}}, now)
	if err != nil {
		return err
	}
	next.Jobs = append(next.Jobs, j)
	next.Receipts[id] = receipt
	return s.commit(next)
}
func (s *Service) Retry(id string, revision int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	i := findJob(next, id)
	if i < 0 {
		return failure(404, "Delivery not found")
	}
	j := next.Jobs[i]
	if j.Status == "queued" && j.Revision == revision+1 {
		return nil
	}
	if j.Status != "failed" || revision != j.Revision {
		return failure(409, "Delivery changed or cannot be retried")
	}
	di := findDestination(next, j.DestinationID)
	if di < 0 || !next.Destinations[di].Enabled || next.Destinations[di].Revision != j.DestinationRevision {
		return failure(409, "Destination changed; create a new test instead")
	}
	if pending(next) >= maxQueue {
		return failure(503, "Notification queue is full")
	}
	j.Status = "queued"
	j.Attempts = 0
	j.Error = ""
	j.Next = s.now().UTC()
	j.UpdatedAt = timestamp(j.Next)
	j.Revision++
	next.Jobs[i] = j
	return s.commit(next)
}
func retryDelay(attempt int) time.Duration {
	cap := 5 * time.Second * time.Duration(1<<min(attempt, 10))
	cap = min(cap, 30*time.Minute)
	return time.Duration(rand.Int64N(int64(cap))) + time.Second
}

// Run owns exactly one delivery loop per service instance. User handlers never
// wait on a provider. A successful HTTP message can be duplicated if the remote
// accepts it before our durable acknowledgement; the event ID remains stable.
func (s *Service) Run(ctx context.Context) {
	go s.runBrowsers(ctx)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.deliver(ctx); err != nil {
				slog.Warn("notification delivery state unavailable")
			}
		}
	}
}
func (s *Service) deliver(ctx context.Context) error {
	s.mu.Lock()
	now := s.now().UTC()
	var chosen job
	var dest destination
	blocked := map[string]bool{}
	for _, j := range s.state.Jobs {
		if j.Status != "queued" {
			continue
		}
		// Maintain per-request/destination order while other destinations and
		// unrelated requests can progress during backoff.
		key := j.DestinationID + ":" + j.Event.Subject
		if j.Event.Subject == "" {
			key = j.ID
		}
		if blocked[key] {
			continue
		}
		blocked[key] = true
		i := findDestination(s.state, j.DestinationID)
		if i < 0 || !s.state.Destinations[i].Enabled || s.state.Destinations[i].Revision != j.DestinationRevision {
			continue
		}
		d := s.state.Destinations[i]
		if (d.Provider == "discord" && now.Before(s.state.GlobalPause)) || now.Before(d.PausedUntil) || now.Before(j.Next) {
			continue
		}
		chosen = j
		dest = d
		break
	}
	s.mu.Unlock()
	if chosen.ID == "" || ctx.Err() != nil {
		return nil
	}
	result := s.client.dispatch(ctx, dest, chosen.Event)
	if ctx.Err() != nil {
		return nil
	} // keep unacknowledged item for restart
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.clone()
	i := findJob(next, chosen.ID)
	if i < 0 {
		return nil
	}
	j := next.Jobs[i]
	// A concurrent edit/remove can cancel an in-flight job. Never enqueue to
	// a replacement credential; an already-started network call may complete.
	if j.Status != "queued" || j.Revision != chosen.Revision {
		return nil
	}
	now = s.now().UTC()
	j.Attempts++
	j.Revision++
	j.UpdatedAt = timestamp(now)
	j.Error = result.message
	di := findDestination(next, j.DestinationID)
	if di >= 0 && result.pause > 0 {
		next.Destinations[di].PausedUntil = now.Add(result.pause)
	}
	if result.global && result.pause > 0 {
		next.GlobalPause = now.Add(result.pause)
	}
	switch {
	case result.message == "":
		j.Status = "delivered"
	case result.retry && j.Attempts < maxAttempts && result.pause <= 24*time.Hour && now.Sub(j.Event.Time) < 24*time.Hour:
		j.Next = now.Add(maxDuration(retryDelay(j.Attempts), result.pause))
	default:
		j.Status = "failed"
	}
	if result.invalid && di >= 0 {
		next.Destinations[di].Enabled = false
		next.Destinations[di].Revision++
		cancelJobs(&next, j.DestinationID, now, "Destination credentials rejected; destination disabled")
	}
	next.Jobs[i] = j
	return s.commit(next)
}
