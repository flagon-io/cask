package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/requestid"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

var validSourceID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
var validBinding = regexp.MustCompile(`^[a-f0-9]{64}$`)

const maxDispatchAttempts = 5
const maxReconcileAttempts = 3

type pendingExtension struct {
	Swap   processing.ExtensionSwap `json:"swap"`
	Folder uint64                   `json:"folder,omitempty"`
}

type fulfillmentJob struct {
	LostTorrent       *acquisition.TransferLookup `json:"lost_torrent,omitempty"`
	ManualIdentity    string                      `json:"manual_identity,omitempty"`
	ScheduledDisc     bool                        `json:"scheduled_disc,omitempty"`
	DiscChecks        []contract.VideoInspection  `json:"disc_checks,omitempty"`
	SetHealth         string                      `json:"movie_set_health,omitempty"`
	MovieSet          *processing.MovieSet        `json:"movie_set,omitempty"`
	RepairQueue       []int                       `json:"repair_queue,omitempty"`
	RepairPart        int                         `json:"repair_part,omitempty"`
	MovieSources      []processing.Receipt        `json:"movie_sources,omitempty"`
	ManualSource      *processing.Receipt         `json:"manual_source,omitempty"`
	VideoKey          string                      `json:"video_key,omitempty"`
	KeepBackups       int                         `json:"keep_backups,omitempty"`
	AfterImport       *contract.ApprovalUpgrades  `json:"after_import,omitempty"`
	AutoExtension     bool                        `json:"auto_extension,omitempty"`
	FirstFallback     time.Time                   `json:"first_fallback,omitzero"`
	FeedAlerts        []feedMirror                `json:"feed_alerts,omitempty"`
	FeedMirrors       []feedMirror                `json:"feed_mirrors,omitempty"`
	ExtensionPending  *pendingExtension           `json:"extension_pending,omitempty"`
	ExtensionVideoExt string                      `json:"extension_video_ext,omitempty"`
	ExtensionSource   *processing.Receipt         `json:"extension_source,omitempty"`
	ExtensionApproved bool                        `json:"extension_approved,omitempty"`
	LinkedMovie       bool                        `json:"linked_movie,omitempty"`
	LinkedSeriesID    string                      `json:"linked_series_id,omitempty"`
	PackOwner         string                      `json:"pack_owner,omitempty"`
	ReleaseScope      string                      `json:"release_scope,omitempty"`
	DispatchID        string                      `json:"dispatch_id,omitempty"`
	ReviewDispatch    string                      `json:"review_dispatch,omitempty"`
	StageReceipt      *processing.Receipt         `json:"stage_receipt,omitempty"`
	StagePercent      int                         `json:"stage_percent,omitempty"`
	StageOutcome      string                      `json:"stage_outcome,omitempty"`
	StageID           string                      `json:"stage_id,omitempty"`
	KeepSubtitles     bool                        `json:"keep_subtitles,omitempty"`
	MaxOutputGiB      int                         `json:"max_output_gib,omitempty"`
	Encoder           string                      `json:"encoder,omitempty"`
	ExpectedBytes     int64                       `json:"expected_bytes,omitempty"`
	Usenet            bool                        `json:"usenet,omitempty"`
	SpaceHold         bool                        `json:"space_hold,omitempty"`
	Adopted           bool                        `json:"adopted,omitempty"`
	SwitchID          string                      `json:"switch_id,omitempty"`
	RecoverBackup     bool                        `json:"recover_backup,omitempty"`
	Versions          []archivedRelease           `json:"versions,omitempty"`
	Published         *publication                `json:"publication,omitempty"`
	Restoring         bool                        `json:"restoring,omitempty"`
	ReacquireFolder   uint64                      `json:"reacquire_folder,omitempty"`
	AutoReplace       bool                        `json:"auto_replace,omitempty"`
	PackRetries       int                         `json:"pack_retries,omitempty"`
	PackClientFailed  bool                        `json:"pack_client_failed,omitempty"`
	ReleaseKey        string                      `json:"release_key,omitempty"`
	ReleaseTitle      string                      `json:"release_title,omitempty"`
	AllowedCount      int                         `json:"allowed_count,omitempty"`
	Skipped           []contract.SkippedRelease   `json:"skipped,omitempty"`
	Excluded          []string                    `json:"excluded,omitempty"`
	ReplaceStall      bool                        `json:"replace_stall,omitempty"`
	Watch             *transferWatch              `json:"transfer_watch,omitempty"`
	Upgrade           bool                        `json:"upgrade,omitempty"`
	UpgradeScore      int                         `json:"upgrade_score,omitempty"`
	SelectedTier      int                         `json:"selected_tier,omitempty"`
	SelectedScore     int                         `json:"selected_score,omitempty"`
	Installed         *installedRelease           `json:"installed,omitempty"`
	PackTrialSize     int                         `json:"pack_trial_size,omitempty"`
	PackTrial         string                      `json:"pack_trial,omitempty"`
	PackGroup         string                      `json:"pack_group,omitempty"`
	ClientBinding     string                      `json:"client_binding,omitempty"`
	Independent       bool                        `json:"independent,omitempty"`
	AutoCopy          bool                        `json:"auto_copy,omitempty"`
	Rule              *acquisition.MovieRule      `json:"rule,omitempty"`
	Searches          int                         `json:"searches,omitempty"`
	SearchFailures    int                         `json:"search_failures,omitempty"`
	ImportMode        string                      `json:"import_mode,omitempty"`
	PollErrors        int                         `json:"poll_errors,omitempty"`
	Selection         *acquisition.MovieSelection `json:"selection,omitempty"`
	Hash              string                      `json:"hash,omitempty"`
	Route             contract.FulfillmentRoute   `json:"route"`
	Display           contract.Fulfillment        `json:"display"`
	NextAttempt       time.Time                   `json:"next_attempt"`
	Reconcile         bool                        `json:"reconcile"`
	ReconcileAttempts int                         `json:"reconcile_attempts"`
}

func getRoute(st state, kind string) contract.FulfillmentRoute {
	if r, ok := st.Routes[kind]; ok {
		return r
	}
	return contract.FulfillmentRoute{Kind: kind}
}
func (s *Service) routes() contract.FulfillmentRoutes {
	s.mu.Lock()
	defer s.mu.Unlock()
	rev := 0
	if s.state.Automation.Rule != nil {
		rev = s.state.Automation.Revision
	}
	seriesRev := 0
	if s.state.SeriesAutomation.Enabled {
		seriesRev = s.state.SeriesAutomation.Revision
	}
	return contract.FulfillmentRoutes{SeriesRuleRevision: seriesRev, MovieRuleRevision: rev, Routes: []contract.FulfillmentRoute{getRoute(s.state, "movie"), getRoute(s.state, "series")}}
}
func (s *Service) route(kind string) contract.FulfillmentRoute {
	s.mu.Lock()
	defer s.mu.Unlock()
	return getRoute(s.state, kind)
}
func (c *catalogClient) callDelegation(ctx context.Context, client *http.Client, target *url.URL, method string, input, out any) error {
	return c.callAs(ctx, client, target, method, input, out, "")
}
func (c *catalogClient) callAs(ctx context.Context, client *http.Client, target *url.URL, method string, input, out any, viewer string) error {
	if c == nil {
		return errors.New("Catalog unavailable")
	}
	var b io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		b = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), b)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if viewer != "" {
		req.Header.Set("X-Cask-Subject", viewer)
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	requestid.Propagate(req)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("Catalog unavailable")
	}
	defer res.Body.Close()
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if res.StatusCode != 200 || err != nil || len(data) > limit || json.Unmarshal(data, out) != nil {
		return errors.New("Catalog unavailable or returned an invalid delegation response")
	}
	return nil
}
func (s *Service) setRoute(ctx context.Context, kind string, in contract.FulfillmentRouteWrite) (contract.FulfillmentRoute, error) {
	if !validKind(kind) || in.Revision < 0 {
		return contract.FulfillmentRoute{}, failure(400, "Invalid fulfillment route")
	}
	if in.Enabled {
		t := in.Target
		if t == nil || !validSourceID.MatchString(t.SourceID) || !validBinding.MatchString(t.Binding) || t.QualityProfileID <= 0 || t.RootFolderID <= 0 || t.RootFolderPath == "" || len(t.RootFolderPath) > 2048 {
			return contract.FulfillmentRoute{}, failure(400, "Select a manager, quality profile and root folder")
		}
		if s.catalog == nil {
			return contract.FulfillmentRoute{}, failure(503, "Catalog unavailable")
		}
		var opts catalog.DelegationOptions
		if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.catalog.target.JoinPath("..", "delegation-options", t.SourceID), "GET", nil, &opts); err != nil {
			return contract.FulfillmentRoute{}, failure(503, "Could not validate the selected manager")
		}
		profile, root := false, false
		for _, p := range opts.QualityProfiles {
			if p.ID == t.QualityProfileID {
				profile = true
			}
		}
		for _, r := range opts.RootFolders {
			if r.ID == t.RootFolderID && r.Path == t.RootFolderPath {
				root = true
			}
		}
		if opts.SourceID != t.SourceID || opts.Kind != kind || opts.Binding != t.Binding || !profile || !root {
			return contract.FulfillmentRoute{}, failure(409, "Selected manager settings have changed; refresh the options")
		}
	} else {
		in.Target = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Enabled && kind == "movie" && len(s.state.MovieFollowing) > 0 {
		return contract.FulfillmentRoute{}, failure(409, "Stop following movie lists and collections before enabling delegation")
	}
	if in.Enabled && kind == "series" && s.state.SeriesAutomation.Enabled {
		return contract.FulfillmentRoute{}, failure(409, "Disable automatic series downloads before enabling series delegation")
	}
	if in.Enabled && kind == "series" && len(s.state.Following) > 0 {
		return contract.FulfillmentRoute{}, failure(409, "Stop following seasons before enabling series delegation")
	}
	if in.Enabled && slices.ContainsFunc(s.state.Monitors, func(m monitorRecord) bool { return m.Media.Kind == kind }) {
		return contract.FulfillmentRoute{}, failure(409, "Remove direct monitors for this media type before enabling delegation")
	}
	if kind == "movie" && in.Enabled && s.state.Automation.Rule != nil {
		return contract.FulfillmentRoute{}, failure(409, "Disable automatic movie downloads before enabling movie delegation")
	}
	current := getRoute(s.state, kind)
	if current.Revision != in.Revision {
		return contract.FulfillmentRoute{}, failure(412, "Fulfillment route changed; reload before saving")
	}
	if current.Enabled == in.Enabled && equalTarget(current.Target, in.Target) {
		return current, nil
	}
	// A route cannot be changed during an outstanding write. Queued work
	// is pinned to the previous revision and will require deliberate retry.
	for _, j := range s.state.Jobs {
		if j.Route.Kind == kind && j.Display.Status == "dispatching" {
			return contract.FulfillmentRoute{}, failure(409, "A manager operation is in progress; wait for its result")
		}
	}
	next := s.state
	next.Routes = maps.Clone(next.Routes)
	if next.Routes == nil {
		next.Routes = map[string]contract.FulfillmentRoute{}
	}
	route := contract.FulfillmentRoute{Kind: kind, Revision: current.Revision + 1, FulfillmentRouteConfig: in.FulfillmentRouteConfig}
	next.Routes[kind] = route
	// Immediately pause queued writes bound to the previous route. A
	// read-only reconciliation is allowed to finish against its pinned route.
	next.Jobs = maps.Clone(next.Jobs)
	for id, j := range next.Jobs {
		if j.Route.Kind == kind && pendingJob(j) && !j.Reconcile {
			updateJob(&j, "blocked", "Fulfillment route changed; review and queue again")
			next.Jobs[id] = j
		}
	}
	if err := s.commit(next); err != nil {
		return contract.FulfillmentRoute{}, err
	}
	return route, nil
}
func equalTarget(a, b *catalog.DelegationTarget) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
func putJob(st *state, key string, j fulfillmentJob) {
	st.Jobs = maps.Clone(st.Jobs)
	storeJob(st, key, j)
}

// storeJob writes to a job map already owned by the current transaction.
func storeJob(st *state, key string, j fulfillmentJob) {
	if st.Jobs == nil {
		st.Jobs = map[string]fulfillmentJob{}
	}
	st.Jobs[key] = j
}
func newJob(route contract.FulfillmentRoute) (fulfillmentJob, error) {
	id, err := ident.NewV7()
	if err != nil {
		return fulfillmentJob{}, failure(503, "Could not create fulfillment job")
	}
	return fulfillmentJob{Route: route, Display: contract.Fulfillment{ID: id, Status: "queued", Revision: 1, Message: "Waiting for manager delegation", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}}, nil
}
func attachJob(st *state, r *contract.Request) error {
	st.Jobs = maps.Clone(st.Jobs)
	return stageJob(st, r)
}

func stageJob(st *state, r *contract.Request) error {
	if r.Status == "approved" && r.RequestQuality != "" && getRoute(*st, r.Media.Kind).Enabled {
		return failure(409, "Quality-specific requests require native downloads.")
	}
	// Manager delegation adds a whole title. A season requires native monitoring.
	if r.Status == "approved" && r.Media.Kind == "series" && st.SeriesAutomation.Enabled {
		return attachSeriesApproval(st, *r)
	}
	if r.Status != "approved" || r.Season != nil {
		return nil
	}
	if monitorsTitle(*st, r.Media) {
		return nil
	}
	if r.Media.Kind == "movie" && st.Automation.Rule != nil {
		return stageSearch(st, r)
	}
	route := getRoute(*st, r.Media.Kind)
	if !route.Enabled || route.Target == nil {
		return nil
	}
	j, err := newJob(route)
	if err != nil {
		return err
	}
	storeJob(st, r.ID, j)
	r.Fulfillment = &j.Display
	return nil
}

// Only enrich administrator list responses. Never persist a queue reference
// on the shared display object or expose it through household request history.
func (j fulfillmentJob) transferID() string {
	if j.Usenet || !j.Display.Native || j.Selection == nil || !ident.ValidV7(j.Selection.ClientID) || !validTorrentHash.MatchString(j.Hash) {
		return ""
	}
	return acquisition.ObservationID(j.Selection.ClientID, j.Hash)
}

func (s *Service) withFulfillmentLocked(r contract.Request) contract.Request {
	r.Media.RequestBlocked = s.state.blocks(r.Media)
	if j, ok := s.state.Jobs[r.ID]; ok {
		if (j.Display.Status == "monitoring" || j.Display.Status == "queued" && j.Selection != nil && !j.SpaceHold) && !j.NextAttempt.IsZero() {
			j.Display.NextSearchAt = j.NextAttempt.UTC().Format(time.RFC3339Nano)
		}
		if j.Display.Status == "waiting" {
			j.Display.TransferChecks = j.PollErrors
			if !j.NextAttempt.IsZero() {
				j.Display.NextPoll = j.NextAttempt.UTC().Format(time.RFC3339)
			}
			if j.Watch != nil {
				j.Display.Progress = &j.Watch.Progress
			}
		}
		if j.SpaceHold && (j.Display.Status == "waiting" || j.Display.Status == "queued") {
			j.Display.SpaceHold = true
			if !j.NextAttempt.IsZero() {
				j.Display.NextPoll = j.NextAttempt.UTC().Format(time.RFC3339)
			}
		}
		j.Display.HardlinkImports = s.roots.shared
		j.Display.CanCheckFile = j.requestFileRecorded()
		j.Display.CanFollowTorrent = j.canFollowTorrent()
		if j.MovieSet != nil && (j.Display.Status == "imported" || j.Display.Status == "import_failed") {
			j.Display.MovieParts = len(j.MovieSet.Files)
			if j.SetHealth != "" && j.SetHealth != "verified" {
				j.Display.Message = "Movie file check found a problem. Check movie parts to review each disc."
			}
		}
		j.Display.CanImport = j.MovieSet == nil && j.ReacquireFolder == 0 && !j.Restoring && s.roots.remote != "" && j.Selection != nil && j.Hash != "" && (j.Display.Status == "submitted" || j.Display.Status == "import_failed")
		r.Fulfillment = &j.Display
	} else {
		r.Fulfillment = nil
	}
	return r
}

// Only discard a selection before attempting a submission. Keep exclusions,
// upgrade history and pack membership through a schedule change.
func (j *fulfillmentJob) discardPreview() {
	if j.Selection == nil {
		return
	}
	j.Selection = nil
	j.ReleaseTitle, j.ReleaseKey, j.PackOwner = "", "", ""
	j.ExpectedBytes, j.SelectedScore, j.SelectedTier, j.Usenet = 0, 0, 0, false
	if j.Display.Attempts > 0 {
		j.Display.Attempts--
	}
}

func updateJob(j *fulfillmentJob, status, message string) {
	if status != "waiting" {
		j.ReplaceStall = false
	}
	if status != "import_failed" {
		j.Display.CanChooseVideo = false
	} else if j.VideoKey != "" && j.allowsVideoReview() {
		// A chosen file can still fail later checks, such as audio or quality.
		j.Display.CanChooseVideo = true
	}
	if status == "imported" || j.Hash == "" {
		j.ManualSource = nil
		j.ManualIdentity = ""
	}
	if j.Hash == "" || status == "dispatching" {
		j.MovieSources = nil
		j.MovieSet = nil
		j.SetHealth = ""
		j.DiscChecks = nil
		j.ScheduledDisc = false
		j.RepairPart = 0
		j.RepairQueue = nil
		j.VideoKey = ""
	}
	if status != "needs_review" {
		j.ReviewDispatch = ""
	}
	switch status {
	case "submitted", "waiting", "imported", "available", "cancelled", "import_failed":
		j.FirstFallback = time.Time{}
	}
	if status != "importing" {
		j.ExtensionPending = nil
	}
	if status != "waiting" && status != "importing" {
		j.ExtensionApproved = false
	}
	if status != "import_failed" && !j.ExtensionApproved {
		j.ExtensionSource = nil
		j.ExtensionVideoExt = ""
	}
	j.PackClientFailed = false
	if status != "dispatching" && j.DispatchID != "" {
		j.DispatchID = ""
		j.ReconcileAttempts = 0
	}
	j.Display.ReleaseHold = false
	if status != "queued" && status != "waiting" {
		j.SpaceHold = false
	}
	j.StageOutcome = ""
	if j.StageID == "" {
		j.StagePercent = 0
	}
	if status != "waiting" && status != "submitted" && status != "importing" {
		j.Display.PreviewID = ""
	}
	j.Display.Status = status
	j.Display.Message = message
	j.Display.Revision++
	j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
}
func pendingJob(j fulfillmentJob) bool {
	switch j.Display.Status {
	case "monitoring", "queued", "retrying", "reconciling", "dispatching":
		return true
	}
	return false
}
func (s *Service) queueFulfillment(id string, revision int) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		if r.Season != nil {
			return contract.Request{}, failure(409, "Monitor the requested season in Cask instead of delegating the whole series")
		}
		if r.Status != "approved" {
			return contract.Request{}, failure(409, "Only approved requests may be delegated")
		}
		j, exists := s.state.Jobs[id]
		if j.Display.Native && j.Display.Status == "blocked" && getRoute(s.state, r.Media.Kind).Enabled && j.Display.Revision == revision {
			prev := j.Display.Revision
			var err error
			j, err = newJob(getRoute(s.state, r.Media.Kind))
			if err != nil {
				return contract.Request{}, err
			}
			j.Display.Revision = prev + 1
			next := s.state
			putJob(&next, id, j)
			if err := s.commit(next); err != nil {
				return contract.Request{}, err
			}
			return s.withFulfillmentLocked(r), nil
		}
		if j.Display.Native {
			return contract.Request{}, failure(409, "This request has a native download job")
		}
		if exists {
			if j.Display.Revision != revision {
				return contract.Request{}, failure(412, "Fulfillment changed; reload the request")
			}
			if pendingJob(j) || j.Display.Status == "delegated" || j.Display.Status == "already_managed" {
				return s.withFulfillmentLocked(r), nil
			}
		} else if revision != 0 {
			return contract.Request{}, failure(412, "Fulfillment changed; reload the request")
		}
		route := getRoute(s.state, r.Media.Kind)
		if exists && j.Display.Status == "needs_review" {
			// This action can only reconcile an ambiguous POST. Never send
			// a second create automatically, even after a route change.
			j.Reconcile = true
			j.ReconcileAttempts = 0
			j.NextAttempt = time.Time{}
			updateJob(&j, "reconciling", "Checking the previous manager operation without adding")
		} else {
			if r.RequestQuality != "" {
				return contract.Request{}, failure(409, "Quality-specific requests require native downloads.")
			}
			if !route.Enabled || route.Target == nil {
				return contract.Request{}, failure(409, "Configure an enabled fulfillment route for this media type first")
			}
			if !exists {
				var err error
				j, err = newJob(route)
				if err != nil {
					return contract.Request{}, err
				}
			} else {
				j.Route = route
				j.Reconcile = false
				j.ReconcileAttempts = 0
				j.NextAttempt = time.Time{}
				j.Display.Attempts = 0
				updateJob(&j, "queued", "Waiting for manager delegation")
			}
		}
		next := s.state
		putJob(&next, id, j)
		if err := s.commit(next); err != nil {
			return contract.Request{}, err
		}
		return s.withFulfillmentLocked(r), nil
	}
	return contract.Request{}, failure(404, "Request not found")
}
func (s *Service) claimFulfillment(now time.Time) (contract.Request, fulfillmentJob, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.startPackUpgradesLocked(); err != nil {
		return contract.Request{}, fulfillmentJob{}, false, err
	}
	for r := range s.state.work() {
		j, ok := s.state.Jobs[r.ID]
		if !ok || j.Display.Status == "monitoring" || !pendingJob(j) || j.NextAttempt.After(now) {
			continue
		}
		next := s.state
		if r.Status != "approved" {
			updateJob(&j, "cancelled", "Request cancelled; no further manager actions")
			putJob(&next, r.ID, j)
			return r, j, false, s.commit(next)
		}
		if j.Selection != nil {
			switch {
			case j.Display.Status == "dispatching" && j.DispatchID != "" && j.ReconcileAttempts < maxReconcileAttempts && s.catalog != nil && s.acquisition != nil:
				j.ReconcileAttempts++
				updateJob(&j, "dispatching", "Checking for a saved submission receipt")
			case j.Display.Status == "dispatching":
				updateJob(&j, "needs_review", "Submission interrupted. Check the download client before taking further action.")
			case j.Rule != nil && ((!j.Independent && (j.Route.Revision != s.state.Automation.Revision || !sameRule(j.Rule, requestRule(s.state.Automation.Rule, r.RequestQuality)))) || j.Rule.CopyToLibrary && s.roots.remote == ""):
				updateJob(&j, "blocked", "Automation settings changed. Review the request.")
			case getRoute(s.state, r.Media.Kind).Enabled:
				updateJob(&j, "blocked", "Delegation is now enabled.")
			default:
				dispatchID, err := ident.NewV7()
				if err != nil {
					return r, j, false, failure(503, "Could not create submission ID")
				}
				j.DispatchID = dispatchID
				j.ReconcileAttempts = 0
				// Pin the reviewed processing settings before checking disk space.
				if p := s.state.Automation.Processing; p != nil && j.Rule != nil && !j.Independent && j.ReacquireFolder == 0 {
					j.Display.FilenameTemplate = p.FilenameTemplate
					j.ImportMode, j.MaxOutputGiB, j.KeepSubtitles = p.Mode, p.MaxOutputGiB, p.KeepSubtitles
				}
				j.Display.Attempts++
				updateJob(&j, "dispatching", "Checking libraries and the selected release")
			}
			putJob(&next, r.ID, j)
			if err := s.commit(next); err != nil {
				return r, j, false, err
			}
			return r, j, j.Display.Status == "dispatching", nil
		}
		if j.Display.Status == "dispatching" {
			// Crash/restart after claim: the manager may already have
			// accepted a POST. Only read-only reconciliation is safe.
			j.Reconcile = true
		}
		current := getRoute(s.state, r.Media.Kind)
		if !j.Reconcile && (!current.Enabled || current.Revision != j.Route.Revision || !equalTarget(current.Target, j.Route.Target)) {
			updateJob(&j, "blocked", "Fulfillment route changed; review and queue again")
			putJob(&next, r.ID, j)
			return r, j, false, s.commit(next)
		}
		if j.Reconcile {
			j.ReconcileAttempts++
		} else {
			j.Display.Attempts++
		}
		updateJob(&j, "dispatching", "Checking connected managers")
		putJob(&next, r.ID, j)
		if err := s.commit(next); err != nil {
			return r, j, false, err
		}
		return r, j, true, nil
	}
	return contract.Request{}, fulfillmentJob{}, false, nil
}
func (s *Service) finishFulfillment(r contract.Request, j fulfillmentJob, out catalog.DelegationResult) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.state.Jobs[r.ID]
	if !ok || current.Display.Revision != j.Display.Revision {
		return nil
	}
	delay := time.Duration(1<<min(j.Display.Attempts, 6))*time.Second + time.Duration(rand.Int64N(int64(time.Second)))
	switch out.Status {
	case "delegated", "already_managed":
		updateJob(&j, out.Status, out.Message)
	case "blocked":
		if j.Reconcile {
			updateJob(&j, "needs_review", out.Message)
		} else {
			updateJob(&j, "blocked", out.Message)
		}
	case "retryable":
		if j.Reconcile {
			if j.ReconcileAttempts >= maxReconcileAttempts {
				updateJob(&j, "needs_review", "Could not confirm the previous operation; review the manager")
			} else {
				updateJob(&j, "reconciling", out.Message)
				j.NextAttempt = time.Now().Add(delay)
			}
		} else if j.Display.Attempts >= maxDispatchAttempts {
			updateJob(&j, "blocked", "Manager checks failed repeatedly; review and retry")
		} else {
			updateJob(&j, "retrying", out.Message)
			j.NextAttempt = time.Now().Add(delay)
		}
	case "not_found":
		if j.ReconcileAttempts >= maxReconcileAttempts {
			updateJob(&j, "needs_review", out.Message)
		} else {
			updateJob(&j, "reconciling", "No match yet; waiting for the manager")
			j.NextAttempt = time.Now().Add(delay)
		}
	default:
		j.Reconcile = true
		if j.ReconcileAttempts >= maxReconcileAttempts {
			updateJob(&j, "needs_review", "Manager operation could not be confirmed; review before retrying")
		} else {
			updateJob(&j, "reconciling", "The previous operation was not confirmed; checking without adding")
			j.NextAttempt = time.Now().Add(delay)
		}
	}
	next := s.state
	putJob(&next, r.ID, j)
	return s.commit(next)
}
func (s *Service) fulfillOne(ctx context.Context) (bool, error) {
	r, j, ok, err := s.claimFulfillment(time.Now())
	if err != nil || !ok {
		return false, err
	}
	if j.Selection != nil {
		return true, s.dispatchMovie(ctx, r, j)
	}
	var out catalog.DelegationResult
	if s.catalog == nil || j.Route.Target == nil {
		out = catalog.DelegationResult{Status: "retryable", Message: "Catalog or target unavailable"}
	} else {
		in := catalog.DelegationInput{Target: *j.Route.Target, Kind: r.Media.Kind, TMDBID: r.Media.TMDBID, TVDBID: r.Media.TVDBID, ReconcileOnly: j.Reconcile}
		err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.catalog.target.JoinPath("..", "delegation"), "PUT", in, &out)
		if err != nil {
			out = catalog.DelegationResult{Status: "uncertain"}
		}
	}
	return true, s.finishFulfillment(r, j, out)
}
func (s *Service) RunFulfillment(ctx context.Context) {
	for ctx.Err() == nil {
		ok, err := s.fulfillOne(ctx)
		if err == nil && ok {
			continue
		}
		delay := time.Second
		wake := s.fulfillmentWake
		if err != nil {
			wake = nil
			slog.Warn("fulfillment state write failed")
			delay = 5 * time.Second
		}
		t := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-wake:
			t.Stop()
		case <-t.C:
		}
	}
}
func validFulfillmentState(st state) bool {
	if !validHistory(st.History) {
		return false
	}
	if !st.validRetiredSkips() || !st.validPackSkips() {
		return false
	}
	if !validMovieUpgrades(st.Automation.ApprovalUpgrades, st.Automation.Rule, st.Automation.Processing) || !validWindow("movie", st.Automation.MovieWindow) || st.Automation.MovieWindow != nil && st.Automation.Rule == nil || !validProcessing(st.Automation.Rule, st.Automation.Processing) || st.Automation.Revision < 0 || st.Automation.Rule != nil && (st.Automation.Revision == 0 || !validRule(st.Automation.Rule) || getRoute(st, "movie").Enabled) {
		return false
	}
	if !validSeriesAutomation(st.SeriesAutomation.SeriesAutomationConfig) || st.SeriesAutomation.Revision < 0 || st.SeriesAutomation.Enabled && (st.SeriesAutomation.Revision == 0 || getRoute(st, "series").Enabled) {
		return false
	}
	if !validFollows(st) || !validMovieFollows(st) || len(st.Routes) > 2 || len(st.Monitors) > maxRequests || len(st.Jobs) > 2*maxRequests {
		return false
	}
	for key, r := range st.Routes {
		if !validKind(key) || r.Kind != key || r.Revision < 1 || (r.Enabled != (r.Target != nil)) {
			return false
		}
	}
	requests := make(map[string]string, len(st.Requests))
	qualities := map[string]string{}
	for _, r := range st.Requests {
		if !validSubtitleRequirements(r.SubtitleRequirements) {
			return false
		}
		if r.Season != nil {
			if _, exists := st.Jobs[r.ID]; exists || r.Media.Kind != "series" || *r.Season < 0 || *r.Season > 999 {
				return false
			}
		}
		if r.RequestQuality != "" && r.RequestQuality != "standard" && r.RequestQuality != "4k" {
			return false
		}
		qualities[r.ID] = r.RequestQuality
		requests[r.ID] = r.Media.Kind
		// Admin projections are never persisted on a request.
		if r.DelugeFollow != nil {
			return false
		}
	}
	for id, f := range st.DelugeFollows {
		if requests[id] == "" || f.Revision < 1 || (f.MatchTitles || f.MatchLooseTitles || f.MatchDates) && requests[id] != "series" {
			return false
		}
		if f.Binding == "" {
			if f != (contract.DelugeFollow{Revision: f.Revision}) {
				return false
			}
			continue
		}
		if _, err := time.Parse(time.RFC3339Nano, f.NextCheck); err != nil || !validBinding.MatchString(f.Binding) || f.Client == "" {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, f.LastCheck); f.LastCheck != "" && err != nil {
			return false
		}
	}
	monitored := map[string]bool{}
	for _, m := range st.Monitors {
		j, ok := st.Jobs[m.ID]
		if !ok || !j.Independent || j.Rule == nil || !ident.ValidV7(m.ID) || requests[m.ID] != "" || !validMonitor(m) || m.Media.PackSpan != nil && (j.PackGroup == "" || !j.Rule.CopyToLibrary) || (m.Media.AbsolutePackEnd != 0) != (j.PackGroup != "" && m.Media.AbsoluteStart != 0) || getRoute(st, m.Media.Kind).Enabled {
			return false
		}
		requests[m.ID] = m.Media.Kind
		monitored[m.ID] = true
	}
	for id, j := range st.Jobs {
		if j.Display.FilenameTemplate != "" && (j.Independent || requests[id] != "movie" || !processing.ValidTemplate(j.Display.FilenameTemplate, false)) {
			return false
		}
		if j.MaxOutputGiB < 0 || j.MaxOutputGiB > 1048576 || !j.validVersions() || !j.validRecovery() {
			return false
		}
		if j.PackTrialSize != 0 && (j.PackTrial == "" || j.PackTrialSize < 2 || j.PackTrialSize > 100) {
			return false
		}
		if j.PackTrial != "" && (!ident.ValidV7(j.PackTrial) || !j.Independent || j.PackGroup != "" || j.Route.Kind != "series" || j.Rule == nil || !j.Rule.CopyToLibrary || j.Selection != nil || j.Installed != nil || j.Published != nil) {
			return false
		}
		if j.PackGroup != "" && (!ident.ValidV7(j.PackGroup) || !j.Independent || j.Route.Kind != "series") {
			return false
		}
		if j.PackOwner != "" && (j.PackGroup == "" || !ident.ValidV7(j.PackOwner)) {
			return false
		}
		if j.AfterImport != nil && (j.Independent || !j.AfterImport.Upgrade || !validUpgrade(j.Rule, j.AfterImport.UpgradeScore)) {
			return false
		}
		if j.Upgrade {
			if !j.Independent || j.PackGroup != "" && j.Installed != nil || !validUpgrade(j.Rule, j.UpgradeScore) || j.Installed != nil && j.Rule.ReleaseRank(j.Installed.Quality, j.Installed.Tier) < 0 {
				return false
			}
		} else if j.Installed != nil || j.UpgradeScore != 0 {
			return false
		}
		if j.Independent != monitored[id] {
			return false
		}
		if j.DispatchID != "" && (!ident.ValidV7(j.DispatchID) || j.Selection == nil || j.Display.Status != "dispatching") {
			return false
		}
		if p := j.Published; p != nil && p.SelectedDeluge && (p.Usenet || p.SeasonPack || p.Download.Sample == "") {
			return false
		}
		if p := j.Published; p != nil && p.ManualIdentity != "" && (p.Usenet || p.Download.Sample == "" || !validBinding.MatchString(p.ManualIdentity)) {
			return false
		}
		if j.ManualIdentity != "" && (j.ManualSource == nil || !validBinding.MatchString(j.ManualIdentity)) {
			return false
		}
		if j.ManualSource != nil && (j.Independent && (j.Rule == nil || !j.Rule.CopyToLibrary) || !j.Independent && (j.Rule != nil || requests[id] != "movie" || !validBinding.MatchString(j.ClientBinding)) || j.Usenet || j.Selection == nil || !validTorrentHash.MatchString(j.Hash) || j.ManualSource.Sample == "" || j.ImportMode != "copy" || j.PackGroup != "") {
			return false
		}
		if j.MovieSet != nil {
			mode := ""
			if j.conversion() {
				mode = j.ImportMode
			}
			if !j.MovieSet.Valid(j.MovieSources) || j.MovieSet.Conversion != mode {
				return false
			}
		}
		if !j.validRepairQueue() {
			return false
		}
		if len(j.MovieSources) > 0 && !j.validMovieSources(requests[id]) {
			return false
		}
		if j.VideoKey != "" && !validBinding.MatchString(j.VideoKey) {
			return false
		}
		if j.ReviewDispatch != "" && !j.canFollowTorrent() {
			return false
		}
		if !validMirrors(j.FeedAlerts) || !validMirrors(j.FeedMirrors) || requests[id] != j.Route.Kind || !validKind(j.Route.Kind) || !ident.ValidV7(j.Display.ID) || j.Display.Revision < 1 || j.Display.Attempts < 0 || j.ReconcileAttempts < 0 {
			return false
		}
		if j.Rule != nil {
			if !validRule(j.Rule) || !j.Display.Native || (!j.Independent && j.Route.Kind != "movie") || j.Route.Target != nil || j.Route.Revision < 1 || j.Searches < 0 || j.SearchFailures < 0 || j.SearchFailures > 5 {
				return false
			}
			if !j.Independent && pendingJob(j) && (j.Route.Revision != st.Automation.Revision || !sameRule(j.Rule, requestRule(st.Automation.Rule, qualities[id]))) {
				return false
			}
			if j.Selection == nil {
				if !(j.Independent && j.Display.Status == "available") && !slices.Contains([]string{"monitoring", "blocked", "cancelled"}, j.Display.Status) {
					return false
				}
				continue
			}
		}
		if j.Selection != nil {
			if !matchesRequestQuality(qualities[id], j.Selection.Quality) {
				return false
			}
			if slices.Contains([]string{"waiting", "importing", "imported", "import_failed"}, j.Display.Status) && (j.Hash == "" || !validImportMode(j.ImportMode)) {
				return false
			}
			if (j.Upgrade || j.AfterImport != nil) && j.Rule.ReleaseRank(j.Selection.Quality, j.SelectedTier) < 0 {
				return false
			}
			if j.Rule != nil && j.Rule.Rank(j.Selection.Quality) < 0 {
				return false
			}
			lateMatch := j.PackGroup != "" && j.Display.Status == "available" && j.Hash != "" && j.ImportMode == "copy"
			if !j.Display.Native || (!j.Independent && j.Route.Kind != "movie") || j.Route.Target != nil || !validSelection(*j.Selection) || !lateMatch && !slices.Contains([]string{"queued", "dispatching", "blocked", "needs_review", "submitted", "cancelled", "waiting", "importing", "imported", "import_failed"}, j.Display.Status) {
				return false
			}
			continue
		}
		if j.Route.Target == nil || j.Display.Native {
			return false
		}
		switch j.Display.Status {
		case "queued", "dispatching", "retrying", "reconciling", "delegated", "already_managed", "blocked", "needs_review", "cancelled":
		default:
			return false
		}
	}
	return true
}
