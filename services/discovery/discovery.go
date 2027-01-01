package discovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/paging"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications/contract"
)

type serviceError struct {
	status  int
	message string
}

func (e serviceError) Error() string           { return e.message }
func failure(status int, message string) error { return serviceError{status, message} }

const maxRequests = 5000
const maxStateBytes = 64 << 20

type state struct {
	Streams          []contract.StreamTicket               `json:"stream_tickets,omitempty"`
	Cleanup          cleanupState                          `json:"library_retention,omitzero"`
	LocalImports     []localImport                         `json:"local_imports,omitempty"`
	DelugeFollows    map[string]contract.DelugeFollow      `json:"deluge_follows,omitempty"`
	Accounts         map[string]watchAccount               `json:"watch_accounts,omitempty"`
	SeriesAutomation contract.SeriesAutomation             `json:"series_automation,omitempty"`
	History          []historyRecord                       `json:"fulfillment_history,omitempty"`
	PackSkips        []packSkips                           `json:"pack_skips,omitempty"`
	RetiredSkips     []retiredSkips                        `json:"retired_skips,omitempty"`
	Rotation         workerRotation                        `json:"worker_rotation,omitzero"`
	Watchlists       map[string]contract.Watchlist         `json:"watchlists,omitempty"`
	RequestHistory   map[string][]contract.RequestActivity `json:"request_history,omitempty"`
	Conversations    map[string][]conversationRecord       `json:"conversations,omitempty"`
	Saved            map[string]contract.SavedSearches     `json:"saved_searches,omitempty"`
	Encoder          string                                `json:"encoder,omitempty"`
	Conversions      contract.ConversionSettings           `json:"conversions"`
	SubtitleProfiles contract.SubtitleProfiles             `json:"subtitle_profiles"`
	Reserve          contract.ReserveSettings              `json:"storage_reserve"`
	Checks           contract.FileChecks                   `json:"file_checks"`
	Feeds            map[string]feedCursor                 `json:"feeds,omitempty"`
	Profiles         contract.QualityProfiles              `json:"quality_profiles"`
	Following        []seasonFollow                        `json:"following,omitempty"`
	MovieFollowing   []movieFollow                         `json:"movie_following,omitempty"`
	Monitors         []monitorRecord                       `json:"monitors,omitempty"`
	Automation       contract.MovieAutomation              `json:"movie_automation"`
	Token            string                                `json:"token"`
	Requests         []contract.Request                    `json:"requests"`
	Blocklist        contract.RequestBlocklist             `json:"blocklist"`
	Policy           contract.RequestPolicy                `json:"policy"`
	Outbox           []notifications.Event                 `json:"outbox,omitempty"`
	Routes           map[string]contract.FulfillmentRoute  `json:"fulfillment_routes,omitempty"`
	PlaybackLinks    []catalog.PlaybackLink                `json:"playback_links,omitempty"`
	Jobs             map[string]fulfillmentJob             `json:"fulfillment_jobs,omitempty"`
}

type Service struct {
	intakeWriting      bool
	ircChannels        map[string]string
	watchApprovals     map[string]*watchApproval
	staging            string
	stopEncoder        context.CancelFunc
	testingEncoder     bool
	conversionID       string
	conversionProgress *contract.ConversionProgress
	turns              workerRotation
	seasonWake         chan seasonViewer
	searchWake         chan struct{}
	fulfillmentWake    chan struct{}
	watching           map[string]time.Time
	regularTurn        map[string]bool
	checking           bool
	roots              importRoots
	acquisition        *url.URL
	mu                 sync.Mutex
	state              state
	path               string
	mazeBase           *url.URL
	provider           tmdb
	environmentToken   string
	catalog            *catalogClient
	relay              *notificationRelay
}

// OpenDeployment applies installation defaults only when creating new state.
func OpenDeployment(path, providerURL, initial string) (*Service, error) {
	if initial != autoApprove && initial != approvalRequired && initial != requestsDisabled {
		return nil, errors.New("invalid CASK_INITIAL_APPROVAL")
	}
	return openDiscovery(path, providerURL, initial)
}
func Open(path, providerURL string) (*Service, error) {
	return openDiscovery(path, providerURL, approvalRequired)
}
func openDiscovery(path, providerURL, initial string) (*Service, error) {
	p, err := newTMDB(providerURL)
	if err != nil {
		return nil, err
	}
	s := &Service{
		path: path, provider: p, state: state{Requests: []contract.Request{}, Policy: defaultPolicy()},
		seasonWake: make(chan seasonViewer, 1), searchWake: make(chan struct{}, 1), fulfillmentWake: make(chan struct{}, 1),
	}
	if path == "" {
		return s, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		s.state.Policy.MemberDefault = initial
		s.state.Policy.AdminAutoApprove = initial == autoApprove
		s.state.Policy.StreamPolicy = initial
		return s, nil
	}
	if err != nil {
		return nil, errors.New("cannot read discovery state")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil || len(b) > maxStateBytes || json.Unmarshal(b, &s.state) != nil || !s.state.Cleanup.valid() || !validBlocks(s.state.Blocklist) || !validWatchlists(s.state.Watchlists) || !s.validWatchAccounts() || !validSavedState(s.state.Saved) || !validEncoder(s.state.Encoder) || s.state.Conversions.Revision < 0 || s.state.Reserve.Revision < 0 || !validStorageBudget(s.state.Reserve) || !validChecks(s.state.Checks) || !validToken(s.state.Token) || len(s.state.Requests) > maxRequests || len(s.state.Outbox) > maxOutbox || !validRequestPolicy(s.state.Policy) || !validSubtitleProfiles(s.state.SubtitleProfiles) || !validProfiles(s.state.Profiles) || !s.state.Rotation.valid() || !validFeedState(s.state.Feeds) || !validLocalImports(s.state.LocalImports) || !validFulfillmentState(s.state) {
		return nil, errors.New("invalid discovery state")
	}
	s.turns = s.state.Rotation
	return s, nil
}
func validToken(token string) bool {
	return len(token) <= 4096 && !strings.ContainsAny(token, " \t\r\n\x00")
}
func (s *Service) commit(next state) error {
	// A movie import or another fulfillment owner ends the watch permanently,
	// even if the job is later removed. Retain its revision for stale writes.
	for id, watch := range next.DelugeFollows {
		if _, assigned := next.Jobs[id]; assigned && watch.Binding != "" {
			next.setDelugeFollow(id, contract.DelugeFollow{Revision: watch.Revision + 1})
		}
	}
	if err := next.recordHistory(s.state); err != nil {
		return err
	}
	// Checkpoint scheduling hints with the next normal state write.
	next.Rotation = s.turns
	if s.path != "" {
		data, err := json.Marshal(next)
		// Mirror hints are disposable. Drop them before evicting history.
		if err == nil && len(data) > maxStateBytes {
			next.Jobs = maps.Clone(next.Jobs)
			for id, j := range next.Jobs {
				j.FeedMirrors = nil
				next.Jobs[id] = j
			}
			data, err = json.Marshal(next)
		}
		// Never crowd out existing state or an in-flight job with history.
		for err == nil && len(data) > maxStateBytes && len(next.History) > 0 {
			next.History = next.History[(len(next.History)+1)/2:]
			data, err = json.Marshal(next)
		}
		if err != nil || len(data) > maxStateBytes {
			return failure(503, "Could not persist discovery state")
		}
		dir := filepath.Dir(s.path)
		if os.MkdirAll(dir, 0700) != nil {
			return failure(503, "Could not persist discovery state")
		}
		f, err := os.CreateTemp(dir, ".discovery-*")
		if err != nil {
			return failure(503, "Could not persist discovery state")
		}
		defer os.Remove(f.Name())
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil || closeErr != nil || os.Rename(f.Name(), s.path) != nil {
			return failure(503, "Could not persist discovery state")
		}
	}
	s.state = next
	return nil
}

// SetEnvironmentToken is called before the HTTP service starts. An explicitly
// provisioned credential is managed by the deployment, not the browser.
func (s *Service) SetEnvironmentToken(token string) error {
	if !validToken(token) {
		return errors.New("invalid CASK_TMDB_READ_TOKEN")
	}
	s.environmentToken = token
	return nil
}
func (s *Service) token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.environmentToken != "" {
		return s.environmentToken
	}
	return s.state.Token
}
func (s *Service) Settings() contract.Settings {
	return contract.Settings{Configured: s.token() != "", ManagedByEnvironment: s.environmentToken != ""}
}
func (s *Service) configure(ctx context.Context, token string) (contract.Settings, error) {
	if s.environmentToken != "" {
		return contract.Settings{}, failure(409, "TMDB credential is managed by the deployment; update CASK_TMDB_READ_TOKEN")
	}
	token = strings.TrimSpace(token)
	if !validToken(token) {
		return contract.Settings{}, failure(400, "Invalid TMDB token")
	}
	if token != "" {
		var out struct {
			Images json.RawMessage `json:"images"`
		}
		if err := s.provider.get(ctx, token, s.provider.base.JoinPath("configuration"), &out); err != nil {
			return contract.Settings{}, err
		}
		if len(out.Images) == 0 {
			return contract.Settings{}, failure(503, "Invalid metadata provider response")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Token = token
	if err := s.commit(next); err != nil {
		return contract.Settings{}, err
	}
	return contract.Settings{Configured: token != ""}, nil
}

type actor struct {
	subject string
	admin   bool
}

// Search enriches provider results with active local request state. No
// requester identity or disconnected library metadata is exposed by discovery.
func (s *Service) Search(ctx context.Context, kind, query string, page int) (contract.SearchResult, error) {
	return s.browse(ctx, kind, query, page, "", 0, filters{})
}
func (s *Service) browse(ctx context.Context, kind, query string, page int, region string, provider int, f filters) (contract.SearchResult, error) {
	out, err := s.provider.browse(ctx, s.token(), kind, query, page, region, provider, f)
	if err != nil {
		return out, err
	}
	s.markRequests(kind, out.Items)
	return out, nil
}

func (s *Service) markRequests(kind string, items []contract.Media) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type identity struct {
		kind string
		id   int
	}
	active := make(map[identity]string)
	for _, item := range s.state.Requests {
		if item.Season == nil && (item.Media.Kind == kind || kind == "all") && (item.Status == "pending" || item.Status == "approved") {
			active[identity{item.Media.Kind, item.Media.TMDBID}] = item.Status
		}
	}
	for i := range items {
		items[i].RequestStatus = active[identity{items[i].Kind, items[i].TMDBID}]
	}
}

func (s *Service) create(ctx context.Context, a actor, input contract.RequestInput) (contract.Request, error) {
	var seasons []int
	if input.Season != nil {
		seasons = []int{*input.Season}
	}
	items, err := s.createTitle(ctx, a, input.Kind, input.TMDBID, seasons, input.SubtitleRequirements, input.RequestQuality)
	if err != nil {
		return contract.Request{}, err
	}
	return items[0], nil
}

func (s *Service) requestSeasons(ctx context.Context, a actor, in contract.SeasonBatchInput) (contract.SeasonBatchResult, error) {
	seasons := slices.Clone(in.Seasons)
	slices.Sort(seasons)
	if len(seasons) < 1 || len(seasons) > 20 || len(slices.Compact(seasons)) != len(in.Seasons) {
		return contract.SeasonBatchResult{}, failure(400, "Choose 1 to 20 distinct seasons")
	}
	created, err := s.createTitle(ctx, a, "series", in.TMDBID, seasons, in.SubtitleRequirements, in.RequestQuality)
	return contract.SeasonBatchResult{Created: created}, err
}

// An empty selection is reserved for whole-title requests. Validate metadata
// once, then stage all quota checks, notifications and approvals atomically.
func (s *Service) createTitle(ctx context.Context, a actor, kind string, id int, seasons []int, subtitles []contract.SubtitleRequirement, quality string) ([]contract.Request, error) {
	if !s.canRequestQuality(a, quality) {
		return nil, failure(403, "This account is not permitted to request media")
	}
	if !validSubtitleRequirements(subtitles) {
		return nil, failure(400, "Choose up to five distinct subtitle requirements.")
	}
	media, err := s.provider.detail(ctx, s.token(), kind, id)
	if err != nil {
		return nil, err
	}
	for _, n := range seasons {
		if media.Kind != "series" || n < 0 || n > 999 || (n == 0 && !media.HasSpecials) || (n > 0 && !slices.Contains(media.SeasonNumbers, n)) {
			return nil, failure(400, "Choose a listed season for this series")
		}
	}
	if canViewCatalog(ctx) && media.Kind == "movie" {
		list := []contract.Media{media}
		s.enrich(ctx, list)
		if list[0].Availability == "on_server" {
			return nil, failure(409, "This movie is already on a connected media server")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	policy, quality := s.qualityPolicyLocked(a, quality)
	if policy == requestsDisabled {
		return nil, failure(403, "This account is not permitted to request media")
	}
	for _, item := range s.state.Requests {
		if item.Media.Kind == media.Kind && item.Media.TMDBID == media.TMDBID && (item.Status == "pending" || item.Status == "approved") {
			if item.Season != nil && len(seasons) > 0 && !slices.Contains(seasons, *item.Season) {
				continue
			}
			return nil, failure(409, "An active request already covers all or part of this selection")
		}
	}
	if media.Kind == "movie" && monitorsTitle(s.state, media) {
		return nil, failure(409, "This movie is already monitored")
	}
	next := s.state
	batch := beginRequests(&next, a, policy)
	var created []contract.Request
	for i := range max(1, len(seasons)) {
		var season *int
		if len(seasons) > 0 {
			season = &seasons[i]
		}
		item, err := batch.add(media, season, subtitles, quality)
		if err != nil {
			return nil, err
		}
		created = append(created, item)
	}
	if err := s.commit(next); err != nil {
		return nil, err
	}
	return created, nil
}

// The first append detaches both slices. Clone the job map and calculate
// rolling limits once per transaction, including every item in a collection.
type requestBatch struct {
	next   *state
	member actor
	policy string
	usage  []contract.QuotaUsage
}

func beginRequests(next *state, a actor, policy string) requestBatch {
	next.Requests = slices.Clip(next.Requests)
	next.Outbox = slices.Clip(next.Outbox)
	if policy == autoApprove {
		next.Jobs = maps.Clone(next.Jobs)
	}
	return requestBatch{next: next, member: a, policy: policy, usage: memberUsage(next, a, time.Now().UTC())}
}
func (b requestBatch) add(media contract.Media, season *int, subtitles []contract.SubtitleRequirement, quality string) (contract.Request, error) {
	next := b.next
	if next.blocks(media) {
		return contract.Request{}, failure(409, "This title is blocked for requests")
	}
	media.SeasonNumbers = nil
	media.Players = nil
	media.Availability = ""
	media.RequestStatus = ""
	if len(next.Requests) >= maxRequests {
		return contract.Request{}, failure(409, "Request history is full")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return contract.Request{}, failure(503, "Could not create request")
	}
	at := time.Now().UTC()
	for i, q := range b.usage {
		if q.Kind != media.Kind {
			continue
		}
		if q.Used >= q.Limit {
			return contract.Request{}, failure(409, "Your "+q.Kind+" limit is reached. Check Requests for the next available slot.")
		}
		b.usage[i].Used++
	}
	now := at.Format(time.RFC3339Nano)
	// Keep the canonical title and image, not the full provider synopsis.
	media.Overview = ""
	item := contract.Request{RequestQuality: quality, Season: season, ID: hex.EncodeToString(raw[:]), Media: media, RequestedBy: b.member.subject, Status: "pending", CreatedAt: now, UpdatedAt: now}
	item.SubtitleRequirements = slices.Clone(subtitles)
	if b.policy == autoApprove {
		item.Status = "approved"
		item.ApprovalMode = "automatic"
	}

	if err := stageJob(next, &item); err != nil {
		return contract.Request{}, err
	}
	stored := item
	stored.SubtitleRequirements = slices.Clone(item.SubtitleRequirements)
	stored.Fulfillment = nil
	next.Requests = append(next.Requests, stored)
	if err := stageEvent(next, item, "request."+item.Status, item.UpdatedAt); err != nil {
		return contract.Request{}, err
	}
	return item, nil
}
func (s *Service) list(a actor, offset, limit int) contract.RequestList {
	return s.listFiltered(a, offset, limit, "")
}
func (s *Service) listFiltered(a actor, offset, limit int, status string) contract.RequestList {
	return s.requestWindow(a, offset, limit, requestFilter{status: status}, nil)
}

type requestFilter struct {
	status          string
	issues, replies bool
}

func (s *Service) requestWindow(a actor, offset, limit int, filter requestFilter, pager *paging.Pager) contract.RequestList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.RequestList{Quotas: memberUsage(&s.state, a, time.Now().UTC()), Items: []contract.Request{}, Offset: offset, Limit: limit}
	type row struct {
		index int
		key   paging.Key
	}
	var rows []row
	for i, r := range s.state.Requests {
		if (!a.admin && r.RequestedBy != a.subject) || (filter.status != "" && r.Status != filter.status) {
			continue
		}
		entries := s.state.Conversations[r.ID]
		if filter.issues && openIssue(entries) == "" || filter.replies && !needsReply(entries, r.RequestedBy, a) {
			continue
		}
		key := paging.Key{Name: r.CreatedAt, ID: r.ID}
		if filter.replies {
			at, _ := time.Parse(time.RFC3339Nano, entries[len(entries)-1].CreatedAt)
			key = paging.Key{Rank: at.UnixNano(), ID: r.ID}
		}
		rows = append(rows, row{i, key})
	}
	key := func(i int) paging.Key { return rows[i].key }
	// Oldest unanswered first in the reply queue, newest requests elsewhere.
	descending := !filter.replies
	sort.Slice(rows, func(i, j int) bool {
		if descending {
			return key(i).Compare(key(j)) > 0
		}
		return key(i).Compare(key(j)) < 0
	})
	out.Total = len(rows)
	start, end := pager.Window(out.Total, offset, limit, descending, key)
	out.Offset = start
	for _, item := range rows[start:end] {
		r := s.withFulfillmentLocked(s.state.Requests[item.index])
		if follow, ok := s.state.DelugeFollows[r.ID]; a.admin && ok && r.Status == "approved" && r.Fulfillment == nil {
			r.DelugeFollow = &follow
		}
		if a.admin && r.Fulfillment != nil {
			job := s.state.Jobs[r.ID]
			r.Fulfillment.TransferID = job.transferID()
			if r.Media.Kind == "movie" && r.Status == "approved" {
				r.Fulfillment.Inspections = job.fileInspections()
			}
		}
		entries := s.state.Conversations[r.ID]
		r.NeedsReply = needsReply(entries, r.RequestedBy, a)
		if len(entries) > 0 {
			r.LastMessageAt = entries[len(entries)-1].CreatedAt
		}
		r.ConversationCount = len(entries)
		r.OpenIssue = openIssue(entries)
		out.Items = append(out.Items, r)
	}
	s.state.episodeProgress(out.Items)
	return out
}
func stageDecision(next *state, i int, decision string, a actor, explicitMonitor bool) (contract.Request, error) {
	r := next.Requests[i]
	updated := time.Now().UTC().Format(time.RFC3339Nano)
	recordDecision(next, r, decision, a, updated)
	if f := next.DelugeFollows[r.ID]; decision == "cancelled" && f.Binding != "" {
		next.setDelugeFollow(r.ID, contract.DelugeFollow{Revision: f.Revision + 1})
	}
	r.Status = decision
	if decision == "approved" {
		r.ApprovalMode = "manual"
	}
	r.UpdatedAt = updated
	if !explicitMonitor {
		if err := attachJob(next, &r); err != nil {
			return contract.Request{}, err
		}
	}
	stored := r
	stored.Fulfillment = nil
	next.Requests[i] = stored
	if err := appendEvent(next, r); err != nil {
		return contract.Request{}, err
	}
	return r, nil
}

func (s *Service) decide(a actor, id, decision string) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Requests = append([]contract.Request{}, next.Requests...)
	for i, r := range next.Requests {
		if r.ID != id || (!a.admin && r.RequestedBy != a.subject) {
			continue
		}
		switch decision {
		case "approved", "declined":
			if !a.admin {
				return contract.Request{}, failure(403, "Administrator access required")
			}
		case "cancelled":
			if a.subject != r.RequestedBy && !a.admin {
				return contract.Request{}, failure(403, "Request owner access required")
			}
		default:
			return contract.Request{}, failure(400, "Invalid decision")
		}
		if r.Status == decision {
			return s.withFulfillmentLocked(r), nil
		}
		if r.Status != "pending" && !(a.admin && r.Status == "approved" && decision == "cancelled") {
			return contract.Request{}, failure(409, "This request cannot be changed")
		}
		if decision == "approved" && next.blocks(r.Media) {
			return contract.Request{}, failure(409, "Unblock this title before approval")
		}
		if j, ok := next.Jobs[r.ID]; ok && decision == "cancelled" {
			if j.Display.Status == "dispatching" || j.Display.Status == "importing" {
				return contract.Request{}, failure(409, "Wait for the current operation before cancelling")
			}
			if j.Display.Status == "waiting" {
				updateJob(&j, "cancelled", "Import cancelled. The download was left in the client.")
				putJob(&next, r.ID, j)
			} else if pendingJob(j) {
				updateJob(&j, "cancelled", "Request cancelled before submission")
				putJob(&next, r.ID, j)
			}
		}
		if decision == "cancelled" && r.Status == "approved" {
			if err := cancelApprovalMonitors(&next, r.ID); err != nil {
				return contract.Request{}, err
			}
		}
		r, err := stageDecision(&next, i, decision, a, false)
		if err != nil {
			return contract.Request{}, err
		}
		if err := s.commit(next); err != nil {
			return contract.Request{}, err
		}
		return s.withFulfillmentLocked(r), nil
	}
	return contract.Request{}, failure(404, "Request not found")
}

func response(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		var e serviceError
		if !errors.As(err, &e) {
			e = serviceError{503, "Discovery unavailable"}
		}
		w.WriteHeader(e.status)
		value = map[string]string{"message": e.message}
	}
	_ = json.NewEncoder(w).Encode(value)
}
func decode(w http.ResponseWriter, r *http.Request, out any) error {
	switch out.(type) {
	case *contract.LibraryUpgradeBatch, *contract.UpgradeBatch, *contract.VersionWrite, *contract.MovieMonitorSelection, *contract.CollectionSelection, *contract.ManagerSelection:
		return decodeLimit(w, r, out, 128<<10)
	case *contract.MonitorInput, *contract.MonitorRuleWrite, *contract.MovieAutomationWrite, *contract.MoviePreviewInput:
		return decodeLimit(w, r, out, 65536)
	}
	return decodeLimit(w, r, out, 8192)
}
func decodeLimit(w http.ResponseWriter, r *http.Request, out any, limit int64) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return failure(400, "Invalid input")
	}
	return nil
}
func param(r *http.Request, name string, defaultValue, minValue, maxValue int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return defaultValue, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minValue || n > maxValue {
		return 0, failure(400, "Invalid pagination")
	}
	return n, nil
}

type catalogScopeKey struct{}

func canViewCatalog(ctx context.Context) bool { v, _ := ctx.Value(catalogScopeKey{}).(bool); return v }

func (s *Service) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		response(w, map[string]string{"service": "discovery", "status": "ok"}, nil)
	})
	register := func(pattern string, admin bool, h func(http.ResponseWriter, *http.Request, actor)) {
		mux.Handle(pattern, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			a := actor{r.Header.Get("X-Cask-Subject"), r.Header.Get("X-Cask-Admin") == "true"}
			if a.subject == "" || len(a.subject) > 256 {
				response(w, nil, failure(401, "Authenticated actor required"))
				return
			}
			if admin && !a.admin {
				response(w, nil, failure(403, "Administrator access required"))
				return
			}
			h(w, r.WithContext(context.WithValue(r.Context(), catalogScopeKey{}, r.Header.Get("X-Cask-Catalog-Access") == "true")), a)
		})))
	}
	s.registerStreams(register)
	s.registerHome(register)
	s.registerWatchAccounts(register)
	s.registerMonitors(token, register)
	s.registerReserve(register)
	s.registerCleanup(register)
	register("PUT /v1/library/matches", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in catalog.LocalMatchBatch
		if err := decodeLimit(w, r, &in, 16384); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.matchLibrary(r.Context(), in)
		response(w, data, err)
	})
	s.registerProfiles(register)
	s.registerSubtitleProfiles(register)
	register("POST /v1/storage/check", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		response(w, s.checkStorage(), nil)
	})
	register("GET /v1/series-automation", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		s.mu.Lock()
		settings := s.state.SeriesAutomation
		s.mu.Unlock()
		response(w, settings, nil)
	})
	register("PUT /v1/series-automation", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.SeriesAutomation
		if err := decodeLimit(w, r, &in, 65536); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.setSeriesAutomation(r.Context(), in)
		response(w, v, err)
	})
	register("GET /v1/movie-automation", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		response(w, s.movieSettings(r.Context()), nil)
	})
	register("PUT /v1/movie-automation", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MovieAutomationWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.setAutomation(r.Context(), in)
		response(w, v, err)
	})
	register("POST /v1/movie-automation/preview", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MoviePreviewInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.previewRule(r.Context(), in)
		response(w, v, err)
	})
	register("GET /v1/settings", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		v := s.Settings()
		v.RequestPolicy, v.FourKPolicy = s.viewerPolicies(a)
		s.mu.Lock()
		v.StreamPolicy = s.state.streamSetting(a.subject)
		s.mu.Unlock()
		if a.admin {
			n := s.notificationBacklog()
			v.NotificationBacklog = &n
		}
		response(w, v, nil)
	})
	register("PUT /v1/settings", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.SettingsInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.configure(r.Context(), in.Token)
		v.RequestPolicy, v.FourKPolicy = s.viewerPolicies(a)
		s.mu.Lock()
		v.StreamPolicy = s.state.streamSetting(a.subject)
		s.mu.Unlock()
		response(w, v, err)
	})
	register("GET /v1/watch-providers", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		v, err := s.provider.watchProviders(r.Context(), s.token(), r.URL.Query().Get("kind"), r.URL.Query().Get("region"))
		response(w, v, err)
	})
	register("GET /v1/saved-searches", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		out, err := s.savedSearches(a, nil)
		response(w, out, err)
	})
	register("PUT /v1/saved-searches", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.SavedSearches
		if err := decodeLimit(w, r, &in, 65536); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.savedSearches(a, &in)
		response(w, out, err)
	})
	register("GET /v1/search", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		page, err := param(r, "page", 1, 1, 500)
		if err != nil {
			response(w, nil, err)
			return
		}
		provider, err := param(r, "provider_id", 0, 0, 2147483647)
		if err != nil {
			response(w, nil, err)
			return
		}
		q := r.URL.Query()
		year, e1 := param(r, "year", 0, 0, 9999)
		genre, e2 := param(r, "genre", 0, 0, 2147483647)
		rating, e3 := param(r, "min_rating", 0, 0, 10)
		if e1 != nil || e2 != nil || e3 != nil {
			response(w, nil, failure(400, "Invalid discovery filters"))
			return
		}
		f := filters{release: q.Get("release"), sort: q.Get("sort"), year: year, genre: genre, rating: rating}
		v, err := s.browse(r.Context(), q.Get("kind"), q.Get("query"), page, q.Get("region"), provider, f)
		if err == nil && canViewCatalog(r.Context()) {
			s.enrich(r.Context(), v.Items)
		}
		response(w, v, err)
	})
	register("GET /v1/media/{kind}/{id}/trailers", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			response(w, nil, failure(400, "Invalid title"))
			return
		}
		out, err := s.provider.trailers(r.Context(), s.token(), r.PathValue("kind"), id)
		response(w, out, err)
	})
	register("GET /v1/people/{id}", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			response(w, nil, failure(400, "Invalid person"))
			return
		}
		out, err := s.provider.person(r.Context(), s.token(), id)
		response(w, out, err)
	})
	register("GET /v1/media/{kind}/{id}/credits", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			response(w, nil, failure(400, "Invalid title"))
			return
		}
		out, err := s.provider.credits(r.Context(), s.token(), r.PathValue("kind"), id)
		response(w, out, err)
	})
	register("GET /v1/people/{id}/titles", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		page, pageErr := param(r, "page", 1, 1, 500)
		if err != nil || pageErr != nil {
			response(w, nil, failure(400, "Invalid person or page"))
			return
		}
		out, err := s.provider.filmography(r.Context(), s.token(), id, page)
		if err == nil {
			s.markRequests("all", out.Items)
			if canViewCatalog(r.Context()) {
				s.enrich(r.Context(), out.Items)
			}
		}
		response(w, out, err)
	})
	register("GET /v1/media/{kind}/{id}/related", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		page, pageErr := param(r, "page", 1, 1, 500)
		if err != nil || pageErr != nil {
			response(w, nil, failure(400, "Invalid title or page"))
			return
		}
		kind := r.PathValue("kind")
		out, err := s.provider.related(r.Context(), s.token(), kind, id, r.URL.Query().Get("list"), page)
		if err == nil {
			s.markRequests(kind, out.Items)
			if canViewCatalog(r.Context()) {
				s.enrich(r.Context(), out.Items)
			}
		}
		response(w, out, err)
	})
	register("GET /v1/media/{kind}/{id}", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			response(w, nil, failure(400, "Invalid title"))
			return
		}
		var window *contract.MovieWindow
		s.mu.Lock()
		if r.PathValue("kind") == "movie" && s.state.Automation.Rule != nil {
			window = s.state.Automation.MovieWindow
		}
		s.mu.Unlock()
		media, err := s.provider.detailWithWindow(r.Context(), s.token(), r.PathValue("kind"), id, r.URL.Query().Get("region"), window)
		if err != nil {
			response(w, nil, err)
			return
		}
		s.mu.Lock()
		media.RequestBlocked = s.state.blocks(media)
		media.MonitoredMovie = media.Kind == "movie" && monitorsTitle(s.state, media)
		for _, q := range memberUsage(&s.state, a, time.Now().UTC()) {
			if q.Kind == media.Kind {
				media.RequestQuota = &q
			}
		}
		for _, item := range s.state.Requests {
			if item.Media.Kind == media.Kind && item.Media.TMDBID == media.TMDBID && (item.Status == "pending" || item.Status == "approved") {
				if item.Season != nil {
					media.RequestedSeasons = append(media.RequestedSeasons, *item.Season)
				} else {
					media.RequestStatus = item.Status
				}
			}
		}
		s.mu.Unlock()
		if canViewCatalog(r.Context()) {
			items := []contract.Media{media}
			s.enrichMedia(r.Context(), items, true)
			media = items[0]
		}
		response(w, media, nil)
	})
	for _, method := range []string{"GET", "PUT"} {
		register(method+" /v1/requests/{id}/conversation", false, func(w http.ResponseWriter, r *http.Request, a actor) {
			var in *contract.ConversationWrite
			if method == "PUT" {
				in = &contract.ConversationWrite{}
				if err := decode(w, r, in); err != nil {
					response(w, nil, err)
					return
				}
			}
			out, err := s.conversation(a, r.PathValue("id"), in)
			response(w, out, err)
		})
	}
	for _, method := range []string{"GET", "PUT"} {
		register(method+" /v1/requests/{id}/watch", false, func(w http.ResponseWriter, r *http.Request, a actor) {
			if !canViewCatalog(r.Context()) {
				response(w, nil, failure(403, "Library access required"))
				return
			}
			var ep *episodeNumber
			if r.URL.Query().Has("episode") || r.URL.Query().Has("season") {
				season, e1 := param(r, "season", -1, 0, 999)
				episode, e2 := param(r, "episode", -1, 1, 9999)
				if e1 != nil || e2 != nil || season < 0 || episode < 1 {
					response(w, nil, failure(400, "Select a season and episode"))
					return
				}
				ep = &episodeNumber{season, episode}
			}
			out, err := s.followRequest(a, r.PathValue("id"), ep, method == "PUT")
			response(w, out, err)
		})
	}
	register("GET /v1/requests", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		offset, err := param(r, "offset", 0, 0, maxRequests)
		if err != nil {
			response(w, nil, err)
			return
		}
		limit, err := param(r, "limit", 25, 1, 100)
		if err != nil {
			response(w, nil, err)
			return
		}
		status := r.URL.Query().Get("status")
		switch status {
		case "", "pending", "approved", "declined", "cancelled":
		default:
			response(w, nil, failure(400, "Invalid status filter"))
			return
		}
		pager, e := paging.New(w, r, token, a.subject+"|"+strconv.FormatBool(a.admin))
		if e != nil {
			response(w, nil, failure(422, e.Error()))
			return
		}
		filter := requestFilter{
			status:  status,
			issues:  r.URL.Query().Get("open_issues") == "true",
			replies: r.URL.Query().Get("needs_reply") == "true",
		}
		v := s.requestWindow(a, offset, limit, filter, pager)
		if canViewCatalog(r.Context()) {
			media := make([]contract.Media, 0, len(v.Items))
			for _, item := range v.Items {
				media = append(media, item.Media)
			}
			s.enrich(r.Context(), media)
			for i := range v.Items {
				v.Items[i].Media = media[i]
			}
		}
		response(w, v, nil)
	})
	register("POST /v1/requests/seasons", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.SeasonBatchInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.requestSeasons(r.Context(), a, in)
		response(w, v, err)
	})
	register("POST /v1/requests", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.RequestInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.create(r.Context(), a, in)
		response(w, v, err)
	})
	register("PATCH /v1/requests/{id}", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.Decision
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.decide(a, r.PathValue("id"), in.Status)
		response(w, v, err)
	})
	register("PUT /v1/member-grant", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MemberGrantWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.setMemberGrant(in)
		response(w, data, err)
	})
	register("GET /v1/request-blocklist", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.blocksSnapshot(), nil) })
	register("PUT /v1/request-blocklist", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.BlockChange
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.changeBlock(r.Context(), in)
		response(w, v, err)
	})
	register("GET /v1/request-policy", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.requestPolicy(), nil) })
	register("PUT /v1/request-policy", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var p contract.RequestPolicy
		if err := decodeLimit(w, r, &p, 65536); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.setRequestPolicy(p)
		response(w, v, err)
	})
	register("GET /v1/fulfillment-routes", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.routes(), nil) })
	register("GET /v1/fulfillment-routes/{kind}", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		kind := r.PathValue("kind")
		if !validKind(kind) {
			response(w, nil, failure(400, "Invalid media kind"))
			return
		}
		response(w, s.route(kind), nil)
	})
	register("PUT /v1/fulfillment-routes/{kind}", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentRouteWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.setRoute(r.Context(), r.PathValue("kind"), in)
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/start-search", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.StartSearchWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.startSearch(r.PathValue("id"), in)
		response(w, v, err)
	})
	register("GET /v1/requests/{id}/file", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		v, err := s.requestFile(r.PathValue("id"))
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/restore-file", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.restoreRequestFile(r.Context(), r.PathValue("id"), in.Revision)
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/repair-folder", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MovieFolderWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.repairRequestFolder(r.Context(), r.PathValue("id"), in)
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/approve-extension", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.recoverRequest(r.Context(), r.PathValue("id"), in.Revision, nil, true)
		response(w, v, err)
	})
	register("GET /v1/fulfillments/{id}/videos", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		revision, err := param(r, "revision", 0, 1, 2147483647)
		if err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.reviewVideos(r.Context(), r.PathValue("id"), revision)
		response(w, v, err)
	})
	register("PUT /v1/fulfillments/{id}/videos", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.TorrentVideoWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.chooseVideo(r.Context(), r.PathValue("id"), in)
		response(w, v, err)
	})
	register("GET /v1/fulfillments/{id}/movie-parts", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		revision, err := param(r, "revision", 0, 1, 2147483647)
		if err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.reviewMovieParts(r.Context(), r.PathValue("id"), revision)
		response(w, v, err)
	})
	register("PUT /v1/fulfillments/{id}/movie-parts", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MoviePartWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.queueMoviePart(r.Context(), r.PathValue("id"), in)
		response(w, v, err)
	})
	register("PUT /v1/fulfillments/{id}/follow-torrent", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.followTorrent(r.Context(), r.PathValue("id"), in.Revision)
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/check-transfer", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.checkRequestTransfer(r.PathValue("id"), in.Revision)
		response(w, v, err)
	})
	register("PUT /v1/requests/{id}/stop-search", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.stopSearch(r.PathValue("id"), in.Revision)
		response(w, v, err)
	})
	register("PUT /v1/conversions/{id}/stop", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.stopConversion(r.PathValue("id"), in.Revision)
		response(w, out, err)
	})
	register("PUT /v1/conversions/library/{id}/stop", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.stopLibraryConversion(r.PathValue("id"), in.Revision)
		response(w, out, err)
	})
	register("PUT /v1/conversions/encoder", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.EncoderWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.setEncoder(r.Context(), in)
		response(w, out, err)
	})
	register("GET /v1/conversions", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		response(w, s.conversions(), nil)
	})
	register("PUT /v1/conversions", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ConversionSettings
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.setConversions(in)
		response(w, out, err)
	})
	register("PUT /v1/requests/{id}/import", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ImportAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.queueImport(r.PathValue("id"), in)
		response(w, out, err)
	})
	register("GET /v1/requests/{id}/releases", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		out, err := s.previewMovie(r.Context(), r.PathValue("id"), r.URL.Query().Get("quality"))
		response(w, out, err)
	})
	register("PUT /v1/requests/{id}/download", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in acquisition.MovieWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.queueMovie(r.PathValue("id"), in.MovieSelection, in.Revision)
		response(w, out, err)
	})
	register("PUT /v1/requests/{id}/replacement", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in acquisition.MovieWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.recoverRequest(r.Context(), r.PathValue("id"), in.Revision, &in.MovieSelection, false)
		response(w, out, err)
	})
	register("PUT /v1/requests/{id}/fulfillment", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.FulfillmentAction
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.queueFulfillment(r.PathValue("id"), in.Revision)
		response(w, v, err)
	})
	return mux
}
