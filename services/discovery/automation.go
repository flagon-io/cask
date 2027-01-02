package discovery

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func qualityOrder(r *acquisition.MovieRule) string {
	if len(r.QualityTiers) > 0 {
		return strings.Join(r.QualityTiers, " \u2192 ")
	}
	label := r.Quality
	if r.Fallback != "" {
		label += " → " + r.Fallback
	}
	if r.LastChoice != "" {
		label += " → " + r.LastChoice
	}
	return label
}

func validRule(r *acquisition.MovieRule) bool {
	return r != nil && (r.RequiredAudioLanguages == "" || r.CopyToLibrary) && r.QualityLimits.Valid() && r.ValidSources() && validBinding.MatchString(r.ClientBinding)
}
func sameRule(a, b *acquisition.MovieRule) bool {
	return reflect.DeepEqual(a, b)
}

func (s *Service) movieSettings(ctx context.Context) contract.MovieAutomationSettings {
	out := contract.MovieAutomationSettings{HardlinkImports: s.roots.shared, CanImport: s.roots.remote != ""}
	if s.catalog != nil && s.acquisition != nil {
		out.EndpointsAvailable = s.catalog.callDelegation(ctx, s.catalog.client, s.acquisition.JoinPath("endpoints"), "GET", nil, &out.Endpoints) == nil
	}
	if !out.EndpointsAvailable {
		out.Endpoints = acquisition.MovieEndpoints{Sources: []acquisition.MovieEndpoint{}, Clients: []acquisition.MovieEndpoint{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out.MovieAutomation = s.state.Automation
	return out
}

func compatibleEndpoints(endpoints acquisition.MovieEndpoints, rule *acquisition.MovieRule) bool {
	return rule.Compatible(endpoints)
}

func validProcessing(rule *acquisition.MovieRule, p *contract.ImportConfig) bool {
	if p == nil {
		return true
	}
	if rule == nil || !rule.CopyToLibrary || !processing.ValidTemplate(p.FilenameTemplate, false) {
		return false
	}
	if p.Mode == "copy" {
		return p.FilenameTemplate != "" && !p.KeepSubtitles && p.MaxOutputGiB == 0
	}
	return (p.Mode == "transcode" || p.Mode == "selective") && p.MaxOutputGiB >= 0 && p.MaxOutputGiB <= 1048576
}

func (s *Service) setAutomation(ctx context.Context, in contract.MovieAutomationWrite) (contract.MovieAutomation, error) {
	var empty contract.MovieAutomation
	if !validWindow("movie", in.MovieWindow) || in.MovieWindow != nil && !in.Enabled {
		return empty, failure(400, "Enable a rule and select a valid regional release")
	}
	if !validMovieUpgrades(in.ApprovalUpgrades, in.Rule, in.Processing) {
		return empty, failure(400, "Upgrades require original library imports and a fallback or valid score target.")
	}
	if !validProcessing(in.Rule, in.Processing) {
		return empty, failure(400, "Enable imports and check the filename template, conversion mode and output limit.")
	}
	if in.Enabled != (in.Rule != nil) || in.Enabled && !validRule(in.Rule) {
		return empty, failure(400, "Choose a source, client and valid quality limits")
	}
	if in.KeepWaitingImports && (!in.Enabled || !in.Rule.CopyToLibrary) {
		return empty, failure(400, "Keep library imports enabled to finish waiting imports.")
	}
	if in.Enabled {
		settings := s.movieSettings(ctx)
		if !settings.EndpointsAvailable {
			return empty, failure(503, "Could not check acquisition settings")
		}
		if !compatibleEndpoints(settings.Endpoints, in.Rule) {
			return empty, failure(409, "Source or client changed. Refresh before saving.")
		}
		if in.Rule.CopyToLibrary && !settings.CanImport {
			return empty, failure(409, "Configure movie imports before enabling automatic copies")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Automation
	if in.Revision != current.Revision {
		return empty, failure(412, "The movie rule changed. Refresh before saving.")
	}
	if in.KeepWaitingImports && (current.Rule == nil || !current.Rule.CopyToLibrary) {
		return empty, failure(409, "The previous rule did not enable automatic imports.")
	}
	if in.Enabled && getRoute(s.state, "movie").Enabled {
		return empty, failure(409, "Disable movie delegation before enabling automatic downloads")
	}
	if current.ApprovalUpgrades == in.ApprovalUpgrades && reflect.DeepEqual(current.MovieWindow, in.MovieWindow) && sameRule(current.Rule, in.Rule) && reflect.DeepEqual(current.Processing, in.Processing) {
		return current, nil
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	for id, j := range next.Jobs {
		if j.Rule == nil || j.Independent {
			continue
		}
		switch j.Display.Status {
		case "dispatching":
			return empty, failure(409, "Wait for the current download submission to finish")
		case "monitoring", "queued":
			updateJob(&j, "blocked", "Movie rule changed. Choose a release manually.")
			next.Jobs[id] = j
		case "waiting":
			// Dispatch already pinned the rule, client, filename and processing
			// options. Keep the job revision intact, including any pending poll.
			if !j.AutoCopy || in.KeepWaitingImports {
				continue
			}
			j.AutoCopy = false
			j.Watch = nil
			j.Display.FilenameTemplate = ""
			j.ImportMode, j.MaxOutputGiB, j.KeepSubtitles = "", 0, false
			updateJob(&j, "submitted", "Automatic import stopped after a rule change. The download is still in the client.")
			next.Jobs[id] = j
		}
	}
	next.Automation = contract.MovieAutomation{ApprovalUpgrades: in.ApprovalUpgrades, MovieWindow: in.MovieWindow, Processing: in.Processing, Rule: in.Rule, Revision: current.Revision + 1}
	if err := s.commit(next); err != nil {
		return empty, err
	}
	return next.Automation, nil
}

type queryHold struct{ until time.Time }

func (h queryHold) Error() string { return "Source query limit reached" }

func retryDeadline(raw string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	now := time.Now()
	if err != nil || t.Before(now.Add(-time.Minute)) || t.After(now.Add(25*time.Hour)) {
		return time.Time{}, false
	}
	if t.Before(now) {
		t = now
	}
	return t.UTC().Add(time.Duration(1+rand.IntN(60)) * time.Second), true
}

// A preview uses the same selection algorithm as the scheduler. Neither path
// sends an add request. Only the durable fulfillment worker can submit.
func (s *Service) matchRule(ctx context.Context, r contract.Request, rule *acquisition.MovieRule, pack bool, episodes []contract.Episode, waited int, excluded ...string) (contract.MoviePreview, acquisition.MovieSelection, error) {
	q := searchWithRule(r, rule.Quality, rule)
	q.SeasonPack = pack
	q.WaitedMinutes = waited
	return s.matchSearch(ctx, r, q, episodes, excluded...)
}

func (s *Service) matchSearch(ctx context.Context, r contract.Request, q acquisition.MovieSearch, episodes []contract.Episode, excluded ...string) (contract.MoviePreview, acquisition.MovieSelection, error) {
	var preview contract.MoviePreview
	var selection acquisition.MovieSelection
	rule, waited := q.Rule, q.WaitedMinutes
	s.applySkips(&q, r.Media)
	if err := s.attachBoxTitles(ctx, &q, r.Media, episodes); err != nil {
		return preview, selection, err
	}
	if err := s.attachOriginalLanguage(ctx, &q, r.Media); err != nil {
		return preview, selection, err
	}
	attachSeasonCount(&q, episodes)
	s.attachRuntime(ctx, &q, r.Media, episodes)
	if s.catalog == nil || s.acquisition == nil {
		return preview, selection, failure(503, "Could not reach the selected source")
	}
	// Request the winner and three alternatives only when Acquisition can
	// apply all the exclusions before ranking. Older services return all rows.
	target := s.acquisition.JoinPath("preview")
	compact := len(excluded) == 0 || slices.Equal(excluded, q.SkipKeys)
	if compact {
		target.RawQuery = "top=4"
	}
	var opts acquisition.MovieOptions
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, target, "POST", acquisition.MovieDispatch{Search: q}, &opts) != nil {
		return preview, selection, failure(503, "Could not reach the selected source")
	}
	if len(rule.AdditionalSources) > 0 && opts.Sources != 1+len(rule.AdditionalSources) {
		return preview, selection, failure(409, "An indexer changed or is missing. Review the saved sources.")
	}
	if len(rule.QualityTiers) > 0 {
		for _, hit := range opts.Items {
			if rule.ReleaseRank(hit.Quality, hit.QualityTier) < 0 {
				return preview, selection, failure(409, "Cannot verify quality order. Update Acquisition.")
			}
		}
	}
	if !opts.WaitSupported && slices.ContainsFunc(rule.AdditionalSources, func(p acquisition.SourcePreference) bool { return p.WaitMinutes > 0 }) {
		return preview, selection, failure(409, "Update Acquisition before enabling fallback waits.")
	}
	if w := opts.PendingWaitMinutes; w != 0 {
		if w <= waited || !slices.ContainsFunc(rule.AdditionalSources, func(p acquisition.SourcePreference) bool { return p.WaitMinutes == w }) {
			return preview, selection, failure(503, "Invalid fallback wait")
		}
		preview.PendingWaitMinutes = w
	}
	if opts.Unavailable != 0 && (opts.Unavailable >= opts.Sources || len(opts.Items) == 0 && opts.RetryAt == "" && opts.PendingWaitMinutes == 0) {
		if until, ok := retryDeadline(opts.QueryRetryAt); ok && opts.Sources == 1+len(rule.AdditionalSources) {
			if r.ID == "preview" {
				return preview, selection, failure(503, "Source query limit reached. Try again after "+until.Format(time.RFC3339))
			}
			return preview, selection, queryHold{until: until}
		}
		return preview, selection, failure(503, "Could not reach the selected source")
	}
	preview.UnavailableSources = opts.Unavailable
	if opts.Sources != 1+len(rule.AdditionalSources) || len(opts.Clients) != rule.ClientCount() {
		return preview, selection, failure(409, "Source or client changed. Review the movie rule.")
	}
	if len(excluded) > 0 {
		// Older acquisition services cannot prove the listing is different.
		// Fail closed until the services have been upgraded together.
		for _, hit := range opts.Items {
			if !validBinding.MatchString(hit.ReleaseKey) {
				return preview, selection, failure(409, "Cannot verify alternate releases. Update acquisition.")
			}
		}
		opts.Items = slices.DeleteFunc(opts.Items, func(v acquisition.MovieCandidate) bool { return slices.Contains(excluded, v.ReleaseKey) })
	}
	preview.PagesRead, preview.SearchLimited = opts.PagesRead, opts.SearchLimited
	preview.Count = len(opts.Items)
	if compact && len(opts.Items) == 4 && opts.EligibleCount > 4 {
		preview.Count = opts.EligibleCount
	}
	preview.Skipped = opts.Skipped
	preview.RetryAt = opts.RetryAt
	if preview.Count > 0 {
		preview.Best = &opts.Items[0]
		preview.Alternatives = opts.Items[1:min(len(opts.Items), 4)]
		quality := preview.Best.Quality
		// A previous acquisition version can only return exact matches.
		if quality == "" && rule.Fallback == "" && rule.Codec == "" {
			quality = q.Quality
		}
		if rule.Rank(quality) < 0 {
			return contract.MoviePreview{}, selection, failure(503, "Unexpected release quality")
		}
		client := opts.Clients[0]
		if rule.AlternateClient != nil {
			other := opts.Clients[1]
			pair := client.Protocol == "torrent" && other.Protocol == "usenet" || client.Protocol == "usenet" && other.Protocol == "torrent"
			if !pair || client.ID == other.ID {
				return contract.MoviePreview{}, selection, failure(409, "Check the torrent and Usenet clients.")
			}
			if client.Protocol != preview.Best.Protocol {
				client = other
			}
			if client.Protocol != preview.Best.Protocol {
				return contract.MoviePreview{}, selection, failure(409, "No matching download client.")
			}
		}
		selection = acquisition.MovieSelection{ReleaseID: preview.Best.ID, Quality: quality, ClientID: client.ID, ClientRevision: client.Revision}
		if !validSelection(selection) || preview.Best.ReleaseKey != "" && !validBinding.MatchString(preview.Best.ReleaseKey) {
			return contract.MoviePreview{}, selection, failure(503, "Invalid release response")
		}
	}
	return preview, selection, nil
}
func (s *Service) previewRule(ctx context.Context, in contract.MoviePreviewInput) (contract.MoviePreview, error) {
	if !validRule(&in.Rule) || in.TMDBID <= 0 {
		return contract.MoviePreview{}, failure(400, "Select a movie and valid quality limits")
	}
	media, err := s.provider.monitorDetail(ctx, s.token(), "movie", in.TMDBID, in.MovieWindow)
	if err != nil {
		return contract.MoviePreview{}, err
	}
	if in.MovieWindow != nil {
		if media.ReleaseDate == "" {
			return contract.MoviePreview{}, failure(409, "No confirmed regional release date. Automatic searches will wait.")
		}
		if media.ReleaseDate > time.Now().UTC().Format(time.DateOnly) {
			return contract.MoviePreview{}, failure(409, "Automatic searches start on "+media.ReleaseDate+" UTC after verification.")
		}
	}
	if !movieYear.MatchString(media.Year) {
		return contract.MoviePreview{}, failure(409, "Choose a movie with a known release year")
	}
	preview, _, err := s.matchRule(ctx, contract.Request{ID: "preview", Media: media}, &in.Rule, false, nil, 0)
	return preview, err
}

func attachSearch(st *state, r *contract.Request) error {
	st.Jobs = maps.Clone(st.Jobs)
	return stageSearch(st, r)
}

func stageSearch(st *state, r *contract.Request) error {
	j, err := newJob(contract.FulfillmentRoute{Kind: "movie", Revision: st.Automation.Revision})
	if err != nil {
		return err
	}
	j.Rule = requestRule(st.Automation.Rule, r.RequestQuality)
	if j.Rule == nil {
		return qualityConflict()
	}
	if st.Automation.Upgrade && validUpgrade(j.Rule, st.Automation.UpgradeScore) {
		pinned := st.Automation.ApprovalUpgrades
		j.AfterImport = &pinned
	}
	j.Display.Revision = st.Jobs[r.ID].Display.Revision + 1
	j.Display.Native = true
	j.Display.Status = "monitoring"
	j.Display.Message = "Looking for " + qualityOrder(j.Rule)
	if st.Automation.MovieWindow != nil {
		j.Display.ReleaseHold = true
		j.Display.Message = "Checking regional release date"
	}
	if !movieYear.MatchString(r.Media.Year) {
		updateJob(&j, "blocked", "A release year is required for automatic matching.")
	}
	storeJob(st, r.ID, j)
	r.Fulfillment = &j.Display
	return nil
}
func searchSummary(p contract.MoviePreview) string {
	if p.SearchLimited {
		return "No match in the pages checked. Reached the search limit or the source stopped advancing."
	}
	if _, err := time.Parse(time.RFC3339, p.RetryAt); err == nil {
		return "Waiting for the release delay before trying again."
	}
	if len(p.Skipped) == 0 {
		return "No releases returned by this source"
	}
	total := 0
	for _, v := range p.Skipped {
		total += v.Count
	}
	top := p.Skipped[0]
	if top.Reason == "previously_skipped" {
		return fmt.Sprintf("%d skipped · previously skipped releases (%d)", total, top.Count)
	}
	label := map[string]string{"runtime": "runtime unavailable", "runtime_size": "size per minute", "delayed": "release delay", "unknown_age": "unknown publication date", "format_required": "custom format missing", "format_blocked": "blocked custom format", "language": "language label", "audio": "audio label", "edition": "edition label", "excluded": "excluded label", "protocol": "unsupported download", "identity": "different TMDB ID", "missing_id": "missing TMDB ID", "size": "file size", "seeders": "seeder count", "title": "title or episode mismatch", "format": "unsupported release type", "resolution": "resolution", "score": "below minimum score", "codec": "video codec", "settings": "source settings"}[top.Reason]
	if label == "" {
		return "No matching release"
	}
	return fmt.Sprintf("%d skipped · %s (%d)", total, label, top.Count)
}

func (j fulfillmentJob) waitedMinutes(now time.Time) int {
	if j.FirstFallback.IsZero() {
		return 0
	}
	return min(10080, max(0, int(now.Sub(j.FirstFallback)/time.Minute)))
}

func (j *fulfillmentJob) waitForFallback(now time.Time, minutes int) {
	if j.FirstFallback.IsZero() || j.FirstFallback.After(now) {
		j.FirstFallback = now.UTC()
	}
	until := j.FirstFallback.Add(time.Duration(minutes) * time.Minute)
	if until.Before(j.NextAttempt) {
		j.NextAttempt = until
	}
	updateJob(j, "monitoring", "Waiting for preferred indexers until "+until.UTC().Format(time.RFC3339))
}

// Reduce traffic for long-missing titles without expiring the monitor.
// The counter is persisted, so a restart cannot trigger a full backlog scan.
func searchInterval(j fulfillmentJob) time.Duration {
	switch {
	case j.Installed != nil || j.Searches < 4:
		return 30 * time.Minute
	case j.Searches < 10:
		return 2 * time.Hour
	case j.Searches < 18:
		return 12 * time.Hour
	default:
		return 24 * time.Hour
	}
}

// One confirmed source-wide limit covers the already-due backlog on that
// exact connection revision. Preserve first searches (including date and
// library checks), pack reuse, transfers and future retry deadlines.
func (st *state) holdBacklog(id string, job fulfillmentJob, now, until time.Time) {
	hold := func(j fulfillmentJob) fulfillmentJob {
		j.NextAttempt = until
		updateJob(&j, "monitoring", "Source query limit reached. Search will resume automatically.")
		return j
	}
	putJob(st, id, hold(job)) // Clone the job map once for the whole change.
	// Other monitors may have a different set of healthy indexers.
	if len(job.Rule.AdditionalSources) > 0 {
		return
	}
	for key, j := range st.Jobs {
		if key == id || j.Display.Status != "monitoring" || j.Rule == nil ||
			j.Rule.SourceBinding != job.Rule.SourceBinding || len(j.Rule.AdditionalSources) > 0 || j.Display.ReleaseHold || j.Searches == 0 ||
			j.NextAttempt.After(now) || j.Selection != nil || j.PackTrial != "" || j.PackGroup != "" {
			continue
		}
		st.Jobs[key] = hold(j)
	}
}

func (s *Service) searchNext(ctx context.Context, now time.Time) (bool, error) {
	r, j, ok := s.dueSearch(now)
	if !ok {
		return false, nil
	}
	return true, s.searchSelected(ctx, now, r, j)
}

func (s *Service) searchSelected(ctx context.Context, now time.Time, r contract.Request, j fulfillmentJob) error {
	if j.Independent && s.sharedOffline(j) {
		_, err := s.holdMonitor(r, j, r.Media, now, "monitoring", "Shared storage is unavailable. Checking again in five minutes.", 5*time.Minute)
		return err
	}
	var season contract.Season
	if j.Independent && r.Media.Kind == "series" {
		var wait bool
		var err error
		season, wait, err = s.verifyEpisodeSchedule(ctx, r, j, now)
		if wait || err != nil {
			return err
		}
	}
	if r.Media.Kind == "movie" {
		if waiting, err := s.checkMovieSchedule(ctx, r, j, now); waiting || err != nil {
			return err
		}
	}
	if j.Independent {
		if waiting, err := s.checkMonitor(ctx, &r, j, now); waiting || err != nil {
			return err
		}
	}
	if j.PackTrial != "" {
		return s.trySeasonPack(ctx, r, j, now)
	}
	if j.PackGroup != "" {
		// A peer in a different season may have been renumbered since
		// submission. Check the reviewed identities before sharing the job.
		if r.Media.PackSpan != nil {
			if wait, err := s.verifyPackSchedule(ctx, r, j, &season, now); wait || err != nil {
				return err
			}
		}
		if handled, err := s.reusePack(r, j, now); handled {
			return err
		}
		if r.Media.PackSpan == nil {
			if wait, err := s.checkPackSchedule(r, j, season, now); wait || err != nil {
				return err
			}
		}
	}
	preview, selection, err := s.matchRule(ctx, r, j.Rule, j.PackGroup != "", season.Episodes, j.waitedMinutes(now), j.Excluded...)
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Cancellation or an administrator changing the rule during a slow search
	// invalidates the result. Never promote a stale preview to a write.
	current := s.state.Jobs[r.ID]
	if current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision || (!j.Independent && s.state.Automation.Revision != j.Route.Revision) {
		return nil
	}
	// An incomplete search cannot establish that every mirror was checked.
	if err != nil || preview.UnavailableSources > 0 || preview.SearchLimited {
		j.FeedMirrors = nil
	}
	if hold, ok := err.(queryHold); ok {
		next := s.state
		next.holdBacklog(r.ID, j, now, hold.until)
		return s.commit(next)
	}
	if j.Searches < 1<<31-1 {
		j.Searches++
	}
	j.NextAttempt = time.Time{}
	switch {
	case err != nil:
		j.SearchFailures = min(5, j.SearchFailures+1)
		if e, ok := err.(serviceError); ok && e.status == 409 {
			updateJob(&j, "blocked", e.message)
		} else {
			// Only a read failed. Never retry an ambiguous submission here.
			delay := time.Minute << j.SearchFailures
			if j.SearchFailures == 5 {
				delay = time.Hour
			}
			updateJob(&j, "monitoring", "Source unavailable. Retrying automatically.")
			j.NextAttempt = now.Add(delay)
		}
	case preview.Best == nil:
		j.SearchFailures = 0
		updateJob(&j, "monitoring", searchSummary(preview))
		j.NextAttempt = nextReleaseSearch(now, j, preview.RetryAt)
	case !j.improvesRelease(selection.Quality, preview.Best.QualityTier, preview.Best.Score):
		j.SearchFailures = 0
		updateJob(&j, "monitoring", "No better release yet")
		j.NextAttempt = nextReleaseSearch(now, j, preview.RetryAt)
	default:
		j.SearchFailures = 0
		if j.Upgrade || j.AfterImport != nil {
			j.SelectedScore = preview.Best.Score
			j.SelectedTier = preview.Best.QualityTier
		}
		j.FeedMirrors = nil
		j.ExpectedBytes = preview.Best.SizeBytes
		j.Usenet = preview.Best.Protocol == "usenet"
		j.ReleaseTitle = shorten(preview.Best.Title, 180)
		j.ReleaseKey = preview.Best.ReleaseKey
		if j.PackGroup != "" {
			j.PackOwner = r.ID
		}
		j.Selection = &selection
		updateJob(&j, "queued", "Found a matching "+selection.Quality+" release")
	}
	if j.Display.Status == "monitoring" {
		j.NextAttempt = j.NextAttempt.UTC().Add(time.Duration(rand.IntN(90)) * time.Second)
		if err == nil && preview.PendingWaitMinutes > 0 {
			j.waitForFallback(now, preview.PendingWaitMinutes)
		}
	}
	next := s.state
	putJob(&next, r.ID, j)
	if err := s.commit(next); err != nil {
		return err
	}
	if j.Display.Status == "queued" {
		select {
		case s.fulfillmentWake <- struct{}{}:
		default:
		}
	}
	return nil
}
func (s *Service) RunMovieSearches(ctx context.Context) {
	if err := s.resumeMovieDates(time.Now().UTC()); err != nil {
		slog.Warn("could not advance upcoming movie date checks")
	}
	// A single poller limits indexer load even after an extended outage.
	const interval = 3 * time.Second
	tick := time.NewTimer(interval)
	defer tick.Stop()
	wake := s.searchWake
	seasons := time.NewTimer(interval)
	defer seasons.Stop()
	wakeSeason := s.seasonWake
	refresh := func(hint seasonViewer) {
		now := time.Now()
		worked, err := s.refreshNextSeason(ctx, now.UTC(), hint)
		if err != nil {
			slog.Warn("could not persist season update")
		}
		wakeSeason = s.seasonWake
		if worked {
			wakeSeason = nil
		}
		if worked || hint.request == "" {
			seasons.Reset(interval - time.Since(now))
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-seasons.C:
			refresh(seasonViewer{})
			continue
		case hint := <-wakeSeason:
			refresh(hint)
			continue
		case <-tick.C:
		case <-wake:
		}
		// Allow the first viewer to interrupt an idle wait. After selecting
		// work, even a burst of viewers must wait for the next search slot.
		now := time.Now()
		worked, err := s.searchNext(ctx, now.UTC())
		if err != nil {
			slog.Warn("could not persist movie search")
		}
		wake = s.searchWake
		if worked {
			wake = nil
		}
		tick.Reset(interval - time.Since(now))
	}
}

// stopSearch releases one approval for manual selection without cancelling
// the request itself. A write already in flight cannot be interrupted.
func (s *Service) stopSearch(id string, revision int) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		j := s.state.Jobs[id]
		if j.Rule == nil || r.Status != "approved" {
			return contract.Request{}, failure(409, "No automatic search is active")
		}
		if j.Display.Revision != revision {
			return contract.Request{}, failure(412, "Refresh the request before stopping this search")
		}
		if j.Display.Status != "monitoring" && j.Display.Status != "queued" {
			return contract.Request{}, failure(409, "The search has already finished")
		}
		updateJob(&j, "blocked", "Automatic search stopped. Choose a release manually.")
		next := s.state
		putJob(&next, id, j)
		if err := s.commit(next); err != nil {
			return contract.Request{}, err
		}
		return s.withFulfillmentLocked(r), nil
	}
	return contract.Request{}, failure(404, "Request not found")
}

// startSearch applies the exact displayed rule to one earlier approval. Never
// silently adopt an edited rule or overwrite an ambiguous submission.
func (s *Service) startSearch(id string, in contract.StartSearchWrite) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Automation.Rule == nil || in.RuleRevision != s.state.Automation.Revision {
		return contract.Request{}, failure(412, "Movie rule changed. Reload before applying it.")
	}
	if s.state.Jobs[id].Display.Revision != in.Revision {
		return contract.Request{}, failure(412, "Request changed. Reload before applying the movie rule.")
	}
	if in.RecheckRelease {
		j := s.state.Jobs[id]
		if j.Independent || !j.Display.ReleaseHold || s.state.Automation.MovieWindow == nil || j.Route.Revision != in.RuleRevision {
			return contract.Request{}, failure(409, "No regional release check is waiting")
		}
		for _, r := range s.state.Requests {
			if r.ID != id || r.Status != "approved" || r.Media.Kind != "movie" {
				continue
			}
			if err := j.requestDateCheck(time.Now()); err != nil {
				return contract.Request{}, err
			}
			next := s.state
			putJob(&next, id, j)
			if err := s.commit(next); err != nil {
				return contract.Request{}, err
			}
			return s.withFulfillmentLocked(r), nil
		}
		return contract.Request{}, failure(409, "No approved movie is waiting")
	}
	r, err := s.movieLocked(id)
	if err != nil {
		return contract.Request{}, err
	}
	next := s.state
	if err := attachSearch(&next, &r); err != nil {
		return contract.Request{}, err
	}
	if err := s.commit(next); err != nil {
		return contract.Request{}, err
	}
	return s.withFulfillmentLocked(r), nil
}
