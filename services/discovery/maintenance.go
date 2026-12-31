package discovery

import (
	"context"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// A fallback keeps its confirmed transfer separately while the job is free
// to search for upgrades. Never infer a transfer for older publications.
type fallbackTransfer struct {
	VideoKey      string                     `json:"video_key,omitempty"`
	Selection     acquisition.MovieSelection `json:"selection"`
	Hash          string                     `json:"hash"`
	ClientBinding string                     `json:"client_binding"`
}

// Private evidence from the original import. Paths and file identities
// never cross the discovery API.
type publication struct {
	SelectedDeluge     bool                 `json:"selected_deluge,omitempty"`
	MovieRecoveryProof string               `json:"movie_recovery_proof,omitempty"`
	RecoveredLink      bool                 `json:"recovered_link,omitempty"`
	RecoveryOnly       bool                 `json:"recovery_only,omitempty"`
	ManualIdentity     string               `json:"manual_identity,omitempty"`
	SeasonPack         bool                 `json:"season_pack,omitempty"`
	Fallback           *fallbackTransfer    `json:"fallback,omitempty"`
	Usenet             bool                 `json:"usenet,omitempty"`
	MovieFolderInode   uint64               `json:"movie_folder_inode,omitempty"`
	Review             contract.CodecReview `json:"review,omitzero"`
	StreamState        string               `json:"stream_state,omitempty"`
	StreamsChecked     string               `json:"streams_checked,omitempty"`
	Library            processing.Receipt   `json:"library"`
	Download           processing.Receipt   `json:"download"`
	Health             string               `json:"health,omitempty"`
}

func (j fulfillmentJob) recoveryOnly() bool {
	return j.Published != nil && j.Published.RecoveryOnly
}

func (j fulfillmentJob) linkedRecovery() bool {
	return (j.LinkedMovie || j.LinkedSeriesID != "") && j.Published != nil && (j.Published.RecoveryOnly || j.Published.RecoveredLink)
}

func (j fulfillmentJob) canReacquire() bool {
	return j.PackGroup == "" && j.missingForSearch()
}

func (st state) canReacquireEpisode(j fulfillmentJob) bool {
	return j.PackGroup != "" && j.missingForSearch() && st.canLeavePack(j)
}

func (j fulfillmentJob) missingForSearch() bool {
	if !j.Independent || j.Rule == nil || j.Rule.SourceBinding == j.Rule.ClientBinding || !j.Rule.CopyToLibrary || j.PackTrial != "" || j.ReacquireFolder != 0 || j.conversion() || j.Published == nil || j.Published.Health != "missing" || j.Published.Library.Sample == "" || j.StageID != "" || j.SwitchID != "" {
		return false
	}
	if j.Restoring {
		return j.Display.Status == "import_failed" || j.Display.Status == "waiting" && j.PollErrors > 0
	}
	return j.checkableFile() && j.Display.Status != "import_failed"
}

func (j fulfillmentJob) canRestore() bool {
	if j.LinkedMovie && !j.linkedRecovery() && (!j.Adopted || j.Installed == nil || j.Published == nil || j.Published.MovieFolderInode == 0 || j.Installed.File != j.Published.Library || j.Published.Download.Sample == "") {
		return false
	}
	if !j.Independent || j.Published == nil || j.Published.Health != "missing" || j.Published.Download.Inode == 0 {
		return false
	}
	if j.Display.Status == "imported" {
		return j.Hash != "" && j.Selection != nil && j.ImportMode == "copy"
	}
	f := j.Published.Fallback
	return (j.Display.Status == "monitoring" || j.Display.Status == "blocked") && j.checkableFile() &&
		j.Rule != nil && j.Rule.CopyToLibrary && j.Selection == nil && j.Hash == "" && j.Published.Download.Sample != "" &&
		f != nil && f.Hash != "" && validSelection(f.Selection) && f.Selection.Quality == j.Installed.Quality &&
		f.ClientBinding != "" && f.ClientBinding == j.Rule.ClientFor(j.Published.Usenet)
}

// A monitor may still own a video while paused or looking for an upgrade.
// Never race an exchange, restore, or transfer by revising its job mid-flight.
func (j fulfillmentJob) checkableFile() bool {
	if j.Published == nil || j.ReacquireFolder != 0 || j.Restoring || j.SwitchID != "" || j.StageID != "" {
		return false
	}
	switch j.Display.Status {
	case "available":
		return j.Independent && j.recoveryOnly()
	case "imported":
		return true
	case "cancelled", "monitoring", "blocked", "import_failed":
		return j.Independent && j.Upgrade && j.Installed != nil && j.Installed.File == j.Published.Library
	}
	return false
}

func (j fulfillmentJob) fileProblem() bool {
	if j.setProblem() {
		return true
	}
	return j.checkableFile() && j.Published.Health != "" && (j.Published.Health != "verified" || j.Published.StreamState == "no_audio" || j.Published.StreamState == "unknown")
}

// Scheduling only authorizes reusing confirmed, original-quality imports in
// Cask-owned folders or reviewed recovery locations. The worker repeats transfer, ownership, source
// and destination checks before publishing without overwriting.
func (s *Service) restoreSourceHealth(j fulfillmentJob) string {
	p := j.Published
	if j.Display.Status == "imported" && j.ImportMode == "copy" && !j.Usenet && !j.Adopted &&
		(!j.LinkedMovie && j.LinkedSeriesID == "" || j.linkedRecovery()) && p != nil && !p.Usenet && p.MovieFolderInode != 0 &&
		p.Library.Sample != "" && p.Download.Sample != "" && s.roots.remote != "" {
		return p.Download.DownloadHealth(s.roots.downloads)
	}
	return "unavailable"
}

// Request status can change independently of the transfer's revision.
func (st state) approvedRestores() map[string]bool {
	approved := make(map[string]bool)
	for _, r := range st.Requests {
		if r.Status == "approved" {
			approved[r.ID] = true
		}
	}
	return approved
}

// Snapshot under the state lock, perform read-only checks outside it, then
// commit only unchanged job revisions. No paths are supplied by the caller.
func (s *Service) checkFiles(ctx context.Context) (contract.FileReport, error) {
	return s.scanFiles(ctx, time.Now().UTC(), false)
}

func (s *Service) scanFiles(ctx context.Context, now time.Time, scheduled bool) (contract.FileReport, error) {
	var report contract.FileReport
	s.mu.Lock()
	settings := s.state.Checks
	if scheduled {
		due, err := time.Parse(time.RFC3339, settings.Next)
		if err != nil || due.After(now) || s.checking {
			s.mu.Unlock()
			return report, nil
		}
	}
	if s.checking {
		s.mu.Unlock()
		return report, failure(409, "A file check is already running")
	}
	s.checking = true
	started := time.Now()
	defer func() { s.mu.Lock(); s.checking = false; s.mu.Unlock() }()
	pending := make(map[string]fulfillmentJob)
	restore := scheduled && settings.Schedule.RestoreTorrents
	recoverLibrary := scheduled && settings.Schedule.LibraryReplacements > 0
	watches := make(map[string]contract.Media)
	type restoreTarget struct {
		requestID    string
		requestMovie bool
		sourceHealth string
		absent       bool
	}
	targets := make(map[string]*restoreTarget)
	sets := make(map[string]*discCheck)
	if restore {
		for _, r := range s.state.Requests {
			j := s.state.Jobs[r.ID]
			if r.Status != "approved" || r.Media.Kind != "movie" || j.Display.Status != "imported" {
				continue
			}
			if j.MovieSet != nil {
				sets[r.ID] = &discCheck{job: j, requestID: r.ID}
			} else if j.requestFileRecorded() && j.checkableFile() {
				pending[r.ID] = j
				targets[r.ID] = &restoreTarget{requestID: r.ID, requestMovie: true}
			}
		}
	}
	for _, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if j.MovieSet != nil && j.Display.Status == "imported" {
			sets[m.ID] = &discCheck{job: j, requestID: m.RequestID}
		} else if j.checkableFile() {
			pending[m.ID] = j
			if recoverLibrary && j.recoveryOnly() && !m.Media.UseLinkedSeries {
				watches[m.ID] = m.Media
			} else if restore && !m.Media.UseLinkedSeries {
				targets[m.ID] = &restoreTarget{requestID: m.RequestID}
			}
		} else if j.Display.Status == "imported" && j.Published == nil {
			report.Untracked++
		}
	}
	s.mu.Unlock()
	for _, check := range sets {
		if ctx.Err() != nil {
			break
		}
		check.inspect(s.roots, restore, settings.Schedule.RestoreMovieSets)
	}
	results := make(map[string]string, len(pending))
	for id, j := range pending {
		if ctx.Err() != nil {
			break
		}
		p := j.Published
		results[id] = p.Library.Health(s.roots.library)
		if results[id] == "missing" && p.MovieFolderInode != 0 && p.Library.VacantFolder(s.roots.library) != p.MovieFolderInode {
			results[id] = "unavailable"
		}
		if _, watch := watches[id]; watch && results[id] == "missing" && (s.roots.remote == "" || s.sharedOffline(j)) {
			results[id] = "unavailable"
		}
		if target := targets[id]; target != nil && results[id] == "missing" {
			target.sourceHealth = s.restoreSourceHealth(j)
		}
	}
	// Check each original torrent at most once per scan, even for a pack.
	// Bound client checks separately so an outage cannot stall library reporting.
	ids := slices.Sorted(maps.Keys(results))
	if restore && settings.Schedule.DelugeReplacements > 0 {
		lookup, cancel := context.WithTimeout(ctx, 30*time.Second)
		checked := map[acquisition.TransferLookup]bool{}
		for _, id := range ids {
			target := targets[id]
			if target == nil || target.sourceHealth != "missing" || lookup.Err() != nil {
				continue
			}
			j := pending[id]
			if lost, ok := j.originalTorrent(); ok && !s.sharedOffline(j) {
				if _, seen := checked[lost]; !seen {
					checked[lost] = s.delugeAbsent(lookup, lost)
				}
				target.absent = checked[lost]
			}
		}
		cancel()
	}
	inspect := scheduled && settings.Schedule.Streams
	var streams map[string]streamResult
	if inspect {
		streams = s.checkStreams(ctx, pending, results)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if ctx.Err() != nil {
		if scheduled && next.Checks.Revision == settings.Revision && ctx.Err() == context.DeadlineExceeded {
			recordCheck(&next.Checks, started, time.Now().UTC(), true, nil)
			next.Checks.Problem = "File check timed out. Check storage and permissions. Retrying in about 30 minutes."
			next.Checks.Next = time.Now().UTC().Add(30*time.Minute + time.Duration(rand.IntN(120))*time.Second).Format(time.RFC3339)
			if err := s.commit(next); err != nil {
				return contract.FileReport{}, err
			}
		}
		return contract.FileReport{}, failure(503, "File check interrupted. Try again.")
	}
	next.Jobs = maps.Clone(next.Jobs)
	var approved map[string]bool
	if restore && next.Checks.Revision == settings.Revision {
		approved = next.approvedRestores()
	}
	for id, check := range sets {
		check.apply(&next, id, approved, &report)
	}
	for _, id := range ids {
		health := results[id]
		j := next.Jobs[id]
		if j.Display.ID != pending[id].Display.ID || j.Display.Revision != pending[id].Display.Revision || !j.checkableFile() || j.Published != pending[id].Published {
			report.Skipped++
			continue
		}
		target := targets[id]
		if target != nil && target.requestMovie {
			if !approved[id] {
				report.Skipped++
				continue
			}
			report.RequestMovies++
		}
		switch health {
		case "missing":
			report.Missing++
		case "changed":
			report.Changed++
		case "verified":
			report.Verified++
		default:
			report.Unavailable++
		}
		updated := *j.Published
		updated.Health = health
		if health != "verified" {
			updated.StreamState, updated.StreamsChecked = "", ""
			updated.Review = contract.CodecReview{}
		} else if inspect {
			result := streams[id].state
			switch result {
			case "ok":
				report.StreamsOK++
			case "no_audio":
				report.StreamsSilent++
			case "unknown":
				report.StreamsUnknown++
			default:
				report.StreamsDeferred++
			}
			if result != "" {
				updated.Review = streams[id].review
				if updated.Review.EncodeVideo {
					report.VideoConversions++
				}
				if updated.Review.EncodeAudio > 0 {
					report.AudioConversions++
				}
				if updated.Review.DropSubtitles > 0 {
					report.SubtitleLoss++
				}
				updated.StreamState = result
				updated.StreamsChecked = now.UTC().Format(time.RFC3339)
			}
		}
		if updated != *j.Published {
			if updated.Review != j.Published.Review || updated.Health != j.Published.Health || updated.StreamState != j.Published.StreamState {
				// A file check is not a workflow transition. In particular,
				// keep release holds, retries, and extension approvals intact.
				j.Display.Revision++
				j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			}
			j.Published = &updated
			next.Jobs[id] = j
		}
		if media, watch := watches[id]; watch && health == "missing" && next.Checks.Revision == settings.Revision {
			if report.LibrarySearches < settings.Schedule.LibraryReplacements && j.canReacquire() &&
				!getRoute(next, media.Kind).Enabled && !next.blocks(media) && movieStatus(next, media) == "" {
				j.ReacquireFolder = j.Published.MovieFolderInode
				j.AutoReplace = false
				schedule(&j, media, now)
				next.Jobs[id] = j
				report.LibrarySearches++
			} else {
				report.LibrarySkipped++
			}
			continue
		}
		if target == nil || approved == nil || target.requestID != "" && !approved[target.requestID] {
			continue
		}
		if target.sourceHealth == "missing" && settings.Schedule.DelugeReplacements > 0 {
			if target.absent && report.ReplacementSearches < settings.Schedule.DelugeReplacements && next.searchLostTorrent(id, j, now) {
				report.ReplacementSearches++
			} else {
				report.ReplacementSkipped++
			}
		} else if target.sourceHealth == "verified" && (j.canRestore() || target.requestMovie && j.requestFileRecorded()) {
			j.queueOriginalRestore()
			next.Jobs[id] = j
			report.RestoresQueued++
		}
	}
	finished := time.Now().UTC()
	recordCheck(&next.Checks, started, finished, scheduled, &report)
	next.Checks.Last = finished.Format(time.RFC3339)
	next.Checks.Report = &report
	next.Checks.Problem = ""
	if scheduled && next.Checks.Revision == settings.Revision {
		if finished.Before(now) {
			finished = now
		}
		next.Checks.Next = nextCheck(settings.Schedule, finished)
	}
	if err := s.commit(next); err != nil {
		return contract.FileReport{}, err
	}
	return report, nil
}

// The zero value is a pre-schedule installation. Never opt an existing
// installation into background filesystem reads during migration.
func validSchedule(p contract.CheckSchedule) bool {
	if p.LibraryReplacements < 0 || p.LibraryReplacements > 20 || p.Frequency == "manual" && p.LibraryReplacements != 0 {
		return false
	}
	if p.DelugeReplacements < 0 || p.DelugeReplacements > 20 || (p.DelugeReplacements != 0 || p.RestoreMovieSets) && !p.RestoreTorrents {
		return false
	}
	if p.Hour < 0 || p.Hour > 23 || p.Weekday < 0 || p.Weekday > 6 {
		return false
	}
	switch p.Frequency {
	case "manual":
		return !p.RestoreTorrents && !p.Streams && p.Hour == 0 && p.Weekday == 0
	case "daily":
		return p.Weekday == 0
	case "weekly":
		return true
	}
	return false
}

const checkHistoryLimit = 12

func recordCheck(c *contract.FileChecks, started, finished time.Time, scheduled bool, report *contract.FileReport) {
	run := contract.FileCheckRun{Finished: finished.UTC().Format(time.RFC3339Nano), Scheduled: scheduled, DurationMS: max(0, finished.Sub(started).Milliseconds()), Report: report}
	c.History = append([]contract.FileCheckRun{run}, c.History[:min(len(c.History), checkHistoryLimit-1)]...)
}

func validChecks(c contract.FileChecks) bool {
	if len(c.History) > checkHistoryLimit {
		return false
	}
	for _, run := range c.History {
		if _, err := time.Parse(time.RFC3339Nano, run.Finished); err != nil || run.DurationMS < 0 || (run.Report == nil && !run.Scheduled) {
			return false
		}
	}
	if c.Revision == 0 && c.Schedule == (contract.CheckSchedule{}) {
		return c.Next == ""
	}
	if c.Revision < 0 || !validSchedule(c.Schedule) {
		return false
	}
	if c.Schedule.Frequency == "manual" {
		return c.Next == ""
	}
	_, err := time.Parse(time.RFC3339, c.Next)
	return err == nil
}

func nextCheck(p contract.CheckSchedule, now time.Time) string {
	if p.Frequency == "manual" || p.Frequency == "" {
		return ""
	}
	t := now.UTC()
	next := time.Date(t.Year(), t.Month(), t.Day(), p.Hour, 0, 0, 0, time.UTC)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	if p.Frequency == "weekly" {
		next = next.AddDate(0, 0, (7+p.Weekday-int(next.Weekday()))%7)
	}
	return next.Format(time.RFC3339)
}

func (s *Service) fileChecksLocked() contract.FileChecks {
	c := s.state.Checks
	if c.Schedule.Frequency == "" {
		c.Schedule.Frequency = "manual"
	}
	c.Running = s.checking
	return c
}

func (s *Service) setSchedule(in contract.ScheduleWrite, now time.Time) (contract.FileChecks, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.fileChecksLocked()
	if !validSchedule(in.CheckSchedule) {
		return current, failure(400, "Choose a valid file check schedule")
	}
	if in.Revision != current.Revision {
		return current, failure(412, "Schedule changed. Reopen file checks and try again.")
	}
	if current.Schedule == in.CheckSchedule {
		return current, nil
	}
	next := s.state
	next.Checks.Schedule = in.CheckSchedule
	next.Checks.Next = nextCheck(in.CheckSchedule, now)
	next.Checks.Revision++
	next.Checks.Problem = ""
	if err := s.commit(next); err != nil {
		return current, err
	}
	return s.fileChecksLocked(), nil
}

// A missed window runs once on startup. Each worker runs independently of
// acquisition and imports. Only an explicit schedule can queue restores.
func (s *Service) RunFileChecks(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 5*time.Minute)
		_, err := s.scanFiles(check, time.Now().UTC(), true)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("Could not complete scheduled library check")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Prefer unchecked imports, then the oldest completed probe. The persisted
// timestamps keep large libraries moving forward across worker restarts.
func streamOrder(pending map[string]fulfillmentJob, health map[string]string) []string {
	var ids []string
	for id, h := range health {
		if h == "verified" {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		if n := strings.Compare(pending[a].Published.StreamsChecked, pending[b].Published.StreamsChecked); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	return ids
}

type streamResult struct {
	state  string
	review contract.CodecReview
}

func (s *Service) checkStreams(ctx context.Context, pending map[string]fulfillmentJob, health map[string]string) map[string]streamResult {
	// Reserve time for committing identity checks even if the probes run long.
	end := time.Now().Add(2 * time.Minute)
	if deadline, ok := ctx.Deadline(); ok && deadline.Add(-15*time.Second).Before(end) {
		end = deadline.Add(-15 * time.Second)
	}
	ctx, cancel := context.WithDeadline(ctx, end)
	defer cancel()
	results := make(map[string]streamResult)
	for _, id := range streamOrder(pending, health) {
		if ctx.Err() != nil || len(results) >= 1000 {
			break
		}
		p := pending[id].Published.Library
		info, err := p.InspectStreams(ctx, s.roots.library)
		if ctx.Err() != nil {
			break
		}
		switch {
		case err == processing.ErrChanged:
			health[id] = p.Health(s.roots.library)
		case err != nil:
			results[id] = streamResult{state: "unknown"}
		case !info.RecognizedAudio():
			results[id] = streamResult{state: "no_audio", review: info.CodecReview()}
		default:
			results[id] = streamResult{state: "ok", review: info.CodecReview()}
		}
	}
	return results
}

// Reacquisition is a separate, revision-bound choice. Do filesystem reads
// outside the state lock. The worker repeats these checks before each step.
func (s *Service) reacquire(id string, revision int, detach bool) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	s.mu.Lock()
	j, ok := s.state.Jobs[id]
	s.mu.Unlock()
	if !ok || !j.Independent {
		return none, failure(404, "Monitor not found")
	}
	if j.Display.Revision != revision {
		return none, failure(412, "Monitor changed. Refresh before continuing.")
	}
	if !j.missingForSearch() || (j.PackGroup != "") != detach || s.sharedOffline(j) {
		return none, failure(409, "Check the missing file and storage before searching again.")
	}
	folder := j.Published.Library.VacantFolder(s.roots.library)
	if folder == 0 || j.Published.MovieFolderInode != 0 && j.Published.MovieFolderInode != folder {
		return none, failure(409, "The original folder changed or a video appeared. Check files again.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Jobs[id]
	if current.Display.ID != j.Display.ID || current.Display.Revision != revision {
		return none, failure(412, "Monitor changed. Refresh before continuing.")
	}
	if detach && !s.state.canReacquireEpisode(current) || !detach && !current.canReacquire() {
		return none, failure(409, "Check the original transfer and remaining episodes before searching again.")
	}
	for i, m := range s.state.Monitors {
		if m.ID != id {
			continue
		}
		j = current
		next := s.state
		if detach {
			m.Media = next.detachEpisode(i, &j)
		} else {
			resetTransfer(&j)
			j.ReleaseTitle = ""
			j.ExpectedBytes = 0
			j.Usenet = false
		}
		j.Restoring = false
		j.ReacquireFolder = folder
		schedule(&j, m.Media, time.Now().UTC())
		putJob(&next, id, j)
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	return none, failure(404, "Monitor not found")
}
