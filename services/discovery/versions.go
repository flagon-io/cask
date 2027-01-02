package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// Keep PAL and NTSC at the same upgrade level. They can both move to HD.
func higherResolution(current, target string) bool {
	switch current {
	case "480p", "576p":
		return target == "720p" || target == "1080p" || target == "2160p"
	case "720p":
		return target == "1080p" || target == "2160p"
	case "1080p":
		return target == "2160p"
	}
	return false
}

const backupLimit = 20
const backupsFull = "Versions is full. Review old backups in Versions before resuming upgrades."

type archivedRelease struct {
	Trashed  bool             `json:"trashed,omitempty"`
	PurgeID  string           `json:"purge_id,omitempty"`
	Release  installedRelease `json:"release"`
	Archived time.Time        `json:"archived"`
}

func (st state) canAdopt(j fulfillmentJob) bool {
	// Keep a shared submission intact until every selected episode has attached.
	if j.PackGroup != "" && (j.Display.Status != "imported" || !st.canLeavePack(j)) {
		return false
	}
	return j.ReacquireFolder == 0 && j.Independent && j.Installed == nil && j.Rule != nil && j.Rule.CopyToLibrary && !j.Restoring &&
		(j.Display.Status == "available" || j.Display.Status == "imported" && !j.Upgrade && j.ImportMode == "copy" && j.Published != nil)
}

func (j fulfillmentJob) canSwitch() bool {
	return j.ReacquireFolder == 0 && j.Independent && j.Upgrade && j.Installed != nil && (len(j.Versions) > 0 || j.canStage()) && j.StageID == "" && j.SwitchID == "" && !j.Restoring &&
		slices.Contains([]string{"imported", "monitoring", "cancelled", "blocked"}, j.Display.Status)
}

func (j fulfillmentJob) canStage() bool {
	return j.ReacquireFolder == 0 && j.Independent && j.Upgrade && j.Installed != nil && !j.Installed.CompatibleCopy && filepath.Ext(j.Installed.File.Path) == ".mkv" && j.StageID == "" && j.SwitchID == "" && !j.Restoring && len(j.Versions) < backupLimit && !slices.ContainsFunc(j.Versions, func(v archivedRelease) bool { return v.Release.CompatibleCopy }) && (j.Display.Status == "imported" || j.Display.Status == "cancelled")
}

func versionInfo(library, id string, v installedRelease) contract.FileVersion {
	return contract.FileVersion{QualityTier: v.Tier, CompatibleCopy: v.CompatibleCopy, ID: id, Quality: v.Quality, Bytes: v.File.Size, Score: v.Score, Format: strings.TrimPrefix(filepath.Ext(v.File.Path), "."), Verified: v.File.Health(library) == "verified"}
}

// Snapshot before file and catalog I/O. Confirmation repeats the inspection
// and rechecks the monitor revision before authorizing anything.
func (s *Service) versions(ctx context.Context, id string) (contract.FileVersions, error) {
	out, _, err := s.inspectVersions(ctx, id)
	return out, err
}

func (s *Service) inspectVersions(ctx context.Context, id string) (contract.FileVersions, installedRelease, error) {
	var out contract.FileVersions
	var active installedRelease
	s.mu.Lock()
	i := slices.IndexFunc(s.state.Monitors, func(m monitorRecord) bool { return m.ID == id })
	if i < 0 {
		s.mu.Unlock()
		return out, active, failure(404, "Monitor not found")
	}
	m, j := s.state.Monitors[i].Media, s.state.Jobs[id]
	adoption := s.state.canAdopt(j)
	s.mu.Unlock()
	if (!adoption && !j.canSwitch()) || s.roots.library == "" || s.sharedOffline(j) {
		return out, active, failure(409, "No eligible local video or storage is offline.")
	}
	out.KeepBackups = j.KeepBackups
	out.Revision = j.Display.Revision
	out.Backups = []contract.FileVersion{}
	out.Adoption = adoption
	out.CanStage = j.canStage()
	if out.Adoption {
		var problem string
		out.Active, active, problem = s.inspectLocal(ctx, id, m, j)
		if problem != "" {
			return out, active, failure(409, problem)
		}
		j.LinkedMovie = out.Active.LinkedMovie
		if out.Active.LinkedSeries {
			j.LinkedSeriesID = seriesFolderID(active.File)
		}
		j.Upgrade = true
		j.Installed = &active
	} else {
		active = *j.Installed
		out.Active = versionInfo(s.roots.library, "active", active)
		out.Active.Pinned = active.Pinned
		out.Active.ProtectedOriginal = j.protectedOriginal(active)
		if !out.Active.Verified && len(j.Versions) > 0 && active.File.Health(s.roots.library) == "missing" {
			out.Missing = true
			out.CanStage = false
		}
		out.Active.LinkedMovie = j.LinkedMovie
		out.Active.LooseMovie = j.LinkedMovie && active.File.LooseMovie()
		for _, backup := range j.Versions {
			v := versionInfo(s.roots.library, backup.Release.File.VersionID(), backup.Release)
			v.Trashed, v.Purging = backup.Trashed, backup.PurgeID != ""
			v.Pinned = backup.Release.Pinned
			v.ProtectedOriginal = j.protectedOriginal(backup.Release)
			if out.Missing && !v.Trashed {
				op := processing.Recovery{Missing: active.File, Backup: backup.Release.File, Extension: backup.Release.Extension}
				dest, ok := op.Destination()
				v.CanRecover = v.Verified && ok && dest.Health(s.roots.library) == "missing"
			}
			v.CanPurge = !out.Missing && v.Trashed && (v.Verified || v.Purging) && backup.Release.File.Sample != "" && j.fallback(s.roots.library, backup.Release.File) != nil
			v.Format = strings.TrimPrefix(backup.Release.Extension, ".")
			if v.Format == "" {
				v.Format = out.Active.Format
			}
			v.Archived = backup.Archived.UTC().Format(time.RFC3339)
			out.Backups = append(out.Backups, v)
		}
	}
	if out.Missing {
		// Check absence and manager conflicts as for a missing download restore.
		// The linked movie exchange verifies the saved identity before publication.
		j.Installed = nil
		j.Restoring = true
	} else if !out.Active.Verified {
		return out, active, failure(409, "Cannot verify the original file. Check the library before retrying.")
	}
	switch s.monitorAvailability(ctx, m, j) {
	case "no_match":
	case "link_changed":
		if j.LinkedMovie {
			return out, active, failure(409, "Cannot verify the linked movie. Review the match in Library.")
		}
		return out, active, failure(409, "Cannot verify the linked series folder. Review the match in Library.")
	default:
		return out, active, failure(409, "Cannot verify exclusive control. Check the local file and connected media managers.")
	}
	// The manager inventory can take seconds. Do not offer or accept
	// ownership if the reviewed file moved during that request.
	if out.Missing && active.File.Health(s.roots.library) != "missing" {
		return out, active, failure(412, "The video changed during inspection. Review it again.")
	}
	if out.Adoption && active.File.Health(s.roots.library) != "verified" {
		return out, active, failure(412, "The video changed during inspection. Review it again.")
	}
	out.CanRotate = !out.Adoption && !out.Missing && j.canRotate() && len(j.Versions) < backupLimit && !slices.ContainsFunc(out.Backups, func(v contract.FileVersion) bool { return !v.Verified })
	return out, active, nil
}

func resetTransfer(j *fulfillmentJob) {
	j.Selection = nil
	j.Hash, j.ClientBinding, j.ImportMode, j.ReleaseKey = "", "", "", ""
	j.Watch = nil
	j.SelectedTier = 0
	j.SelectedScore, j.Searches, j.SearchFailures, j.PollErrors = 0, 0, 0, 0
	j.AutoCopy = false
	j.NextAttempt = time.Time{}
}

func (s *Service) changeVersion(ctx context.Context, id string, in contract.VersionWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if in.Action != "adopt" && in.InstalledSource != "" {
		return none, failure(400, "Only confirm a source when adopting an existing file.")
	}
	if in.Action != "adopt" && (in.UpgradeScore != 0 || in.Baseline != nil) {
		return none, failure(400, "A score target is only available when starting upgrades.")
	}
	if in.KeepBackups < 0 || in.KeepBackups >= backupLimit || in.KeepBackups != 0 && in.Action != "retention" || in.ConfirmRotation != (in.KeepBackups > 0) {
		return none, failure(400, "Choose a backup limit and explicitly confirm automatic permanent removal.")
	}
	if in.ConfirmRemoval != (in.Action == "purge") {
		return none, failure(400, "Permanent removal requires a separate confirmation.")
	}
	if in.MaxSourcePercent < 0 || in.MaxSourcePercent > 200 || (in.Action != "stage" && in.MaxSourcePercent != 0) {
		return none, failure(400, "Only compatible copies accept a size limit of up to 200% of the original.")
	}
	if in.ImportRule != nil {
		if in.Action != "adopt" {
			return none, failure(400, "A download rule is only allowed when starting upgrades.")
		}
		if err := s.checkImportUpgrade(ctx, in.ImportRule); err != nil {
			return none, err
		}
	}
	info, active, err := s.inspectVersions(ctx, id)
	if err != nil {
		return none, err
	}
	if in.Action == "adopt" {
		if err := s.reviewScore(ctx, id, in.ImportRule, in.Target, in.Baseline, &info.Active, &active); err != nil {
			return none, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.state.Jobs[id]
	if !ok || in.Revision != info.Revision || j.Display.Revision != in.Revision {
		return none, failure(412, "Monitor changed. Reopen the video details.")
	}
	next := s.state
	switch {
	case in.Action == "retention" && !info.Adoption && in.VersionID == "active" && in.Target == "":
		if in.KeepBackups > 0 && (!info.CanRotate || in.KeepBackups < len(j.Versions)) {
			return none, failure(409, "Keep at least the current backup count. Review Trash, compatible copies and changed files before enabling retention.")
		}
		j.KeepBackups = in.KeepBackups
		j.Display.Revision++
		j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	case info.Missing && in.Action == "recover" && in.Target == "":
		if !slices.ContainsFunc(info.Backups, func(v contract.FileVersion) bool { return v.ID == in.VersionID && v.CanRecover }) {
			return none, failure(409, "Choose a verified backup outside Trash.")
		}
		j.SwitchID = in.VersionID
		j.RecoverBackup = true
		// Keep a completed transfer until promotion succeeds. If the folder
		// or manager changes, the original download can still be restored.
		if j.Display.Status != "imported" {
			resetTransfer(&j)
		}
		updateJob(&j, "cancelled", "Recovering the missing video from a backup. Monitoring is paused.")
	case info.Missing && in.Action != "restore":
		return none, failure(409, "The video is missing. Review recovery options in Versions.")
	case in.Action == "adopt" && info.Adoption && in.VersionID == info.Active.ID:
		if active.ReviewedScore && (ctx.Err() != nil || !active.File.Matches(s.roots.library)) {
			return none, failure(412, "The video changed. Review the current labels again.")
		}
		if info.Active.ReplacementStem != in.ReplacementStem {
			return none, failure(412, "Review and confirm the replacement filename.")
		}
		j.LinkedMovie = info.Active.LinkedMovie
		if info.Active.LinkedSeries {
			j.LinkedSeriesID = seriesFolderID(active.File)
		}
		if j.importOnly() != (in.ImportRule != nil) {
			return none, failure(409, "Review the download settings for this import.")
		}
		if err := next.bindImportUpgrade(id, &j, in.ImportRule, active); err != nil {
			return none, err
		}
		tier, err := adoptionTier(info.Active, in.Target, in.InstalledSource, *j.Rule)
		if err != nil {
			return none, err
		}
		active.Tier = tier
		if err := next.adoptVersion(id, &j, active, in.Target, in.UpgradeScore); err != nil {
			return none, err
		}
	case in.Action == "stage" && info.CanStage && j.canStage() && in.Target == "" && in.VersionID == info.Active.ID:
		stage, err := ident.NewV7()
		if err != nil {
			return none, failure(503, "Could not prepare version")
		}
		resetTransfer(&j)
		j.StageID = stage
		j.StagePercent = in.MaxSourcePercent
		updateJob(&j, "cancelled", "Queued a compatible copy. Monitoring paused. The original stays active.")
	case !info.Adoption && in.Target == "" && slices.Contains([]string{"trash", "restore", "purge", "pin", "unpin"}, in.Action):
		return s.retainVersion(ctx, id, j, in, false)
	case in.Action == "switch" && !info.Adoption && in.Target == "":
		if !slices.ContainsFunc(info.Backups, func(v contract.FileVersion) bool { return v.ID == in.VersionID && v.Verified && !v.Trashed }) {
			return none, failure(409, "The backup is missing or has changed.")
		}
		// Persist intent before the exchange. The single import worker can
		// recognize either layout after a crash without toggling it back.
		j.SwitchID = in.VersionID
		resetTransfer(&j)
		updateJob(&j, "cancelled", "Switching versions. Monitoring is paused.")
	default:
		return none, failure(409, "File or action changed. Reopen the video details.")
	}
	if info.Adoption && info.Active.DetectedTemplate != "" {
		next.Monitors = slices.Clone(next.Monitors)
		next.pinUpgradeTemplate(id, info.Active.DetectedTemplate)
	}
	putJob(&next, id, j)
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: 1}, nil
}

func (j *fulfillmentJob) archive(file processing.Receipt) {
	previous := *j.Installed
	previous.Extension = filepath.Ext(previous.File.Path)
	previous.File = file
	j.Versions = append([]archivedRelease{{Release: previous, Archived: time.Now().UTC()}}, j.Versions...)
	// Older backups always shared the then-active extension.
	for i := range j.Versions {
		if j.Versions[i].Release.Extension == "" {
			j.Versions[i].Release.Extension = previous.Extension
		}
	}
}

func (s *Service) switchVersion(ctx context.Context, r contract.Request, j fulfillmentJob) (bool, error) {
	idx := slices.IndexFunc(j.Versions, func(v archivedRelease) bool { return v.Release.File.VersionID() == j.SwitchID })
	j.SwitchID = ""
	fail := func() (bool, error) {
		return s.saveImport(r.ID, &j, "cancelled", "Could not switch versions. Check the files, storage and connected managers before retrying.")
	}
	if idx < 0 || j.Versions[idx].Trashed || j.Installed == nil {
		j.RecoverBackup = false
		return fail()
	}
	if j.RecoverBackup {
		return s.recoverBackup(ctx, r, j, idx)
	}
	current, chosen := *j.Installed, j.Versions[idx].Release
	active := chosen.File
	active.Path = current.File.Path
	ext := filepath.Ext(current.File.Path)
	different := chosen.Extension != "" && chosen.Extension != ext
	if different {
		active.Path = strings.TrimSuffix(active.Path, ext) + chosen.Extension
	}
	archive := current.File
	archive.Path = chosen.File.Path
	swap := processing.ExtensionSwap{Current: current.File, Incoming: active, Backup: archive}
	completed := false
	if different {
		completed = swap.Recover(s.roots.library)
	} else {
		completed = processing.Swapped(s.roots.library, current.File, chosen.File)
	}
	if !completed {
		if s.monitorAvailability(ctx, r.Media, j) != "no_match" || !chosen.File.Matches(s.roots.library) || ctx.Err() != nil {
			return fail()
		}
		if j.LinkedMovie && !s.prepareMovieExchange(ctx, r.Media, current.File, active, false, "") {
			return fail()
		}
		if different {
			if swap.Apply(s.roots.library) != nil {
				return fail()
			}
		} else if processing.SwapVersion(s.roots.library, current.File, chosen.File) != nil {
			return fail()
		}
	}
	s.catalog.invalidateInventory(ctx)
	current.File, chosen.File = archive, active
	chosen.Extension = ""
	j.Versions = slices.Delete(slices.Clone(j.Versions), idx, idx+1)
	j.archive(current.File)
	j.Installed = &chosen
	j.Published = &publication{Library: chosen.File}
	return s.saveImport(r.ID, &j, "cancelled", "Switched to "+chosen.Quality+". Monitoring paused. The replaced version is available in Versions.")
}

func (j fulfillmentJob) validVersions() bool {
	if p := j.Published; p != nil {
		if p.MovieRecoveryProof != "" && (!j.linkedRecovery() || !j.LinkedMovie || !validBinding.MatchString(p.MovieRecoveryProof)) {
			return false
		}
		if p.RecoveredLink && (!j.linkedRecovery() || p.RecoveryOnly || !j.Independent || j.Adopted || j.Upgrade || j.Installed != nil ||
			p.Library.Sample == "" || p.Download.Sample == "" || p.MovieFolderInode == 0 || j.Rule == nil || !j.Rule.CopyToLibrary ||
			j.ReacquireFolder != 0 && j.ReacquireFolder != p.MovieFolderInode ||
			j.ReacquireFolder == 0 && !j.Restoring && (j.Display.Status != "imported" || j.ImportMode != "copy" || j.Selection == nil || j.Hash == "")) {
			return false
		}
	}
	if j.recoveryOnly() {
		p := j.Published
		if j.LinkedMovie && p.MovieRecoveryProof == "" {
			return false
		}
		if !j.Independent || j.Upgrade || j.Installed != nil || j.PackGroup != "" || j.Restoring || j.LostTorrent != nil ||
			j.Rule == nil || !j.Rule.CopyToLibrary || j.Rule.AlternateClient != nil || len(j.Rule.QualityTiers) != 0 || j.Rule.Fallback != "" ||
			p.Library.Sample == "" || p.Download.Inode != 0 || p.MovieFolderInode == 0 ||
			j.ReacquireFolder != 0 && j.ReacquireFolder != p.MovieFolderInode ||
			j.ReacquireFolder == 0 && (j.Display.Status != "available" || j.Selection != nil || j.Hash != "") {
			return false
		}
	}
	if lost := j.LostTorrent; lost != nil {
		if j.ReacquireFolder == 0 || !validTorrentHash.MatchString(lost.Hash) || lost.ClientRevision < 1 || !ident.ValidV7(lost.ClientID) || j.Rule == nil || !j.Rule.CopyToLibrary || j.Rule.AlternateClient != nil || lost.ClientBinding != j.Rule.ClientBinding {
			return false
		}
	}
	if j.ReacquireFolder != 0 {
		if j.PackGroup != "" || j.Restoring || j.Published == nil || j.Published.Library.Sample == "" || j.Published.Health != "missing" || j.StageID != "" || j.SwitchID != "" {
			return false
		}
		if j.Independent {
			if j.Rule == nil || !j.Rule.CopyToLibrary {
				return false
			}
		} else if j.LostTorrent == nil && (j.Rule != nil || j.Selection == nil || !validImportMode(j.ImportMode)) || j.Published.MovieFolderInode != j.ReacquireFolder || j.Published.Download.Sample == "" {
			return false
		}
	}
	if p := j.ExtensionPending; p != nil && (j.Display.Status != "importing" || !j.Upgrade || j.Installed == nil || !p.Swap.Valid() || p.Swap.Current != j.Installed.File || j.Selection == nil || j.ExtensionSource == nil || !j.ExtensionApproved) {
		return false
	}
	if j.StagePercent < 0 || j.StagePercent > 200 || (j.StagePercent != 0 && j.StageID == "" && j.StageOutcome == "") {
		return false
	}
	if j.StageOutcome != "" && (j.StageID != "" || !j.Independent || j.Display.Status != "cancelled" || j.StageOutcome != "imported" && j.StageOutcome != "import_failed") {
		return false
	}
	if j.LinkedMovie && (j.LinkedSeriesID != "" || j.Route.Kind != "movie") {
		return false
	}
	if j.LinkedMovie && !j.linkedRecovery() && (!j.Adopted || j.Published == nil || j.Installed == nil && j.ReacquireFolder == 0 && (!j.Restoring || j.Published.MovieFolderInode == 0 || j.Published.Download.Sample == "")) {
		return false
	}
	if j.LinkedSeriesID != "" {
		if j.Route.Kind != "series" || !j.Adopted && !j.linkedRecovery() || j.Published == nil || seriesFolderID(j.Published.Library) != j.LinkedSeriesID {
			return false
		}
	}
	if j.KeepBackups < 0 || j.KeepBackups >= backupLimit || (j.Adopted || j.AutoExtension || j.KeepBackups > 0) && !j.Upgrade || len(j.Versions) > backupLimit || len(j.Versions) > 0 && !j.Upgrade {
		return false
	}
	if j.StageReceipt != nil && (j.StageID == "" || j.StageReceipt.VersionID() != j.StageID || j.Installed == nil || filepath.Dir(j.StageReceipt.Path) != filepath.Dir(j.Installed.File.Path)) {
		return false
	}
	if j.StageID != "" {
		candidate := j
		candidate.StageID = ""
		if !ident.ValidV7(j.StageID) || j.Display.Status != "cancelled" || !candidate.canStage() {
			return false
		}
	}
	pending := j.SwitchID != ""
	if j.RecoverBackup && !pending {
		return false
	}
	if pending && (j.Installed == nil || j.Display.Status != "cancelled") {
		return false
	}
	ids := map[string]bool{}
	for _, v := range j.Versions {
		id := v.Release.File.VersionID()
		if j.Rule != nil && len(j.Rule.QualityTiers) > 0 && j.Rule.ReleaseRank(v.Release.Quality, v.Release.Tier) < 0 {
			return false
		}
		if v.Release.Extension != "" && !processing.VideoExtension(v.Release.Extension) || id == "" || ids[id] || v.Archived.IsZero() || !validQuality(v.Release.Quality) {
			return false
		}
		if v.Trashed && j.SwitchID == id || v.PurgeID != "" && (!v.Trashed || !ident.ValidV7(v.PurgeID)) {
			return false
		}
		ids[id] = true
	}
	return !pending || ids[j.SwitchID]
}

func seriesFolderID(file processing.Receipt) string {
	folder := filepath.Dir(filepath.Dir(file.Path))
	return catalog.LibraryItemID("series", filepath.Dir(folder), filepath.Base(folder))
}

func (s *Service) inspectLocal(ctx context.Context, id string, m contract.Media, j fulfillmentJob) (contract.FileVersion, installedRelease, string) {
	var active installedRelease
	target := processing.Movie{LinkedMovie: j.LinkedMovie, LinkedSeries: m.UseLinkedSeries || j.LinkedSeriesID != "", MovieEdition: m.MovieEdition, FilenameTemplate: m.FilenameTemplate, Title: m.Title, TMDBID: m.TMDBID, Year: m.Year, Season: m.SeasonNumber, Episode: m.EpisodeNumber, EpisodeEnd: m.EpisodeEnd, Shared: s.roots.shared}
	local, err := processing.Inspect(ctx, s.roots.library, target)
	if err == processing.ErrSource && !m.UseLinkedSeries && m.Kind == "series" && j.Published == nil {
		target.LinkedSeries = true
		local, err = processing.Inspect(ctx, s.roots.library, target)
	}
	if err == processing.ErrSource && m.Kind == "movie" && j.Published == nil {
		target.LinkedMovie = true
		local, err = processing.Inspect(ctx, s.roots.library, target)
	}
	if err == processing.ErrBaseline {
		return contract.FileVersion{}, active, "The resolution in the filename differs from the video stream. Check the file before approving an upgrade."
	}
	if err == processing.ErrQuality {
		return contract.FileVersion{}, active, "Cannot verify a single 480p, 576p, 720p, 1080p or 2160p video stream."
	}
	if err != nil || j.Published != nil && !j.Published.Library.Identifies(local.File) {
		return contract.FileVersion{}, active, "Expected one matching local file in a tagged folder or a linked movie or series location. Check the filename and other versions."
	}
	active = installedRelease{File: local.File, Quality: local.Quality}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%#v", id, active))))
	file := versionInfo(s.roots.library, fingerprint, active)
	file.AudioLanguages = inspectedLanguages(local.Tracks)
	file.OriginalLanguage = m.OriginalLanguage
	if j.Rule != nil && j.Rule.UsesOriginalLanguage() {
		file.OriginalLanguage = s.originalLanguage(ctx, m)
	}
	file.LinkedMovie = target.LinkedMovie
	file.LooseMovie = target.LinkedMovie && local.File.LooseMovie()
	file.LinkedSeries = local.LinkedSeries
	file.Filename, file.DetectedTemplate = filepath.Base(local.File.Path), local.DetectedTemplate
	file.ReplacementStem = local.ReplacementStem
	if j.Published != nil {
		file.QualityTier = j.SelectedTier
	}
	file.SourceLabel = medianame.ReleaseSource(strings.TrimSuffix(file.Filename, filepath.Ext(file.Filename)))
	file.Width, file.Height = local.Width, local.Height
	file.VideoCodec, file.Tracks = local.VideoCodec, local.Tracks

	return file, active, ""
}

// Called only on a private monitor slice, with a freshly inspected template.
func (st *state) pinUpgradeTemplate(id, pattern string) {
	for i := range st.Monitors {
		if st.Monitors[i].ID == id {
			st.Monitors[i].Media.FilenameTemplate = pattern
			return
		}
	}
}

func (st *state) adoptVersion(id string, j *fulfillmentJob, active installedRelease, target string, score int) error {
	if j.importOnly() {
		return failure(409, "Choose an indexer and download client for this one-time import.")
	}
	rule := *j.Rule
	intermediate := target == "2160p_via_1080p"
	if target == "score" {
		if !active.ReviewedScore || len(rule.QualityTiers) > 0 || active.Tier != 0 || score <= 0 || score-active.Score < max(1, rule.UpgradeDelta) {
			return failure(409, "Set a positive target at least the minimum upgrade gain above the reviewed score.")
		}
		if j.Published != nil && (j.ReleaseKey != "" || j.SelectedScore != 0) && j.SelectedScore > active.Score {
			return failure(409, "The reviewed score is below the original import score. Check the release labels.")
		}
		rule.Quality, rule.Fallback, rule.LastChoice = active.Quality, "", ""
	} else if target == "source_order" {
		if j.SelectedTier != 0 && j.SelectedTier != active.Tier {
			return failure(409, "The selected source does not match the recorded import group.")
		}
		if active.Tier <= max(1, rule.QualityCutoff) || rule.ReleaseRank(active.Quality, active.Tier) < 0 {
			return failure(409, "Choose a current source below the upgrade cutoff.")
		}
	} else {
		if len(rule.QualityTiers) > 0 || active.Tier != 0 {
			return failure(409, "Confirm the installed source in Library or use a resolution-only profile.")
		}
		if intermediate {
			if active.Quality != "720p" {
				return failure(409, "The intermediate 1080p upgrade requires an existing 720p video.")
			}
			target = "2160p"
		}
		if !higherResolution(active.Quality, target) {
			return failure(409, "Choose a higher resolution than the current file.")
		}
		rule.Quality, rule.Fallback, rule.LastChoice = target, active.Quality, ""
		if intermediate {
			rule.Fallback, rule.LastChoice = "1080p", "720p"
		}
	}
	if !validUpgrade(&rule, score) {
		return failure(409, "Choose a score above the release minimum and within the configured points, or leave it blank.")
	}
	if !st.canAdopt(*j) {
		return failure(412, "The shared transfer changed. Review the episode again.")
	}
	// Preserve recovery from an imported video while searching. Only the
	// verified original connection can restore that transfer.
	pub := publication{Library: active.File}
	if p := j.Published; p != nil && j.Display.Status == "imported" && p.Library == active.File && p.Download.Sample != "" &&
		j.ImportMode == "copy" && j.Selection != nil && validSelection(*j.Selection) && j.Selection.Quality == active.Quality &&
		j.Hash != "" && j.ClientBinding != "" && j.ClientBinding == rule.ClientFor(p.Usenet) {
		pub = *p
		pub.RecoveredLink = false
		pub.Health = "verified"
		pub.Fallback = &fallbackTransfer{VideoKey: j.VideoKey, Selection: *j.Selection, Hash: j.Hash, ClientBinding: j.ClientBinding}
	}
	if j.PackGroup != "" {
		index := slices.IndexFunc(st.Monitors, func(m monitorRecord) bool { return m.ID == id })
		if index < 0 {
			return failure(404, "Monitor not found")
		}
		st.detachEpisode(index, j)
	} else {
		resetTransfer(j)
	}
	j.Adopted, j.Upgrade, j.UpgradeScore = true, true, score
	j.Rule = &rule
	j.Installed = &active
	j.Published = &pub
	message := "Watching for a verified " + target + " upgrade"
	if target == "score" {
		message = fmt.Sprintf("Watching for %s upgrades from %d to %d points", active.Quality, active.Score, score)
	} else if target == "source_order" {
		message = "Watching for upgrades to " + upgradeGroup(&rule)
	}
	if intermediate {
		message += " with 1080p accepted along the way"
	}
	updateJob(j, "monitoring", message)
	return nil
}

func (s *Service) importStreams(ctx context.Context, id string) (contract.ImportStreams, error) {
	var out contract.ImportStreams
	s.mu.Lock()
	exists := slices.ContainsFunc(s.state.Monitors, func(m monitorRecord) bool { return m.ID == id })
	j := s.state.Jobs[id]
	s.mu.Unlock()
	if !exists {
		return out, failure(404, "Monitor not found")
	}
	if !j.checkableFile() || s.roots.library == "" || s.sharedOffline(j) {
		return out, failure(409, "No recorded import is available.")
	}
	p := j.Published.Library
	local, err := p.InspectStreams(ctx, s.roots.library)
	if err == processing.ErrQuality {
		return out, failure(409, "Could not identify a single 480p, 576p, 720p, 1080p or 2160p stream. Check the format and ffprobe installation.")
	}
	if err != nil {
		return out, failure(409, "Could not verify the imported file. Run a file check.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Jobs[id]
	if current.Display.Revision != j.Display.Revision || !current.checkableFile() || current.Published.Library != p {
		return out, failure(409, "Import changed. Refresh the monitor.")
	}
	out.Revision = j.Display.Revision
	out.RecognizedAudio = local.RecognizedAudio()
	out.Review = local.CodecReview()
	out.File = contract.FileVersion{ID: "active", Verified: true, Quality: local.Quality, Bytes: p.Size, Format: strings.TrimPrefix(filepath.Ext(p.Path), "."), Width: local.Width, Height: local.Height, VideoCodec: local.VideoCodec, Tracks: local.Tracks}
	return out, nil
}

// Split before multiplying so even 200% of a signed 64-bit size fits.
// The writer interprets zero as unlimited, so clamp tiny budgets to one byte.
func stageByteLimit(size int64, percent int) uint64 {
	if percent == 0 {
		return 0
	}
	n, p := uint64(max(size, 0)), uint64(percent)
	return max(1, n/100*p+n%100*p/100)
}

// Build a hidden alternative. Only the existing reviewed switch operation
// may exchange the active path with a recorded backup.
func (s *Service) stageVersion(ctx context.Context, r contract.Request, j fulfillmentJob) (bool, error) {
	s.mu.Lock()
	if s.staging != "" || s.state.Conversions.Paused || s.state.Jobs[r.ID].Display.Revision != j.Display.Revision {
		s.mu.Unlock()
		return false, nil
	}
	reserve := libraryFloor(s.state.Reserve, s.roots.library)
	if reserve > 0 {
		if s.intakeWriting {
			s.mu.Unlock()
			return false, nil
		}
		for _, other := range s.state.Jobs {
			if other.Display.Status == "importing" {
				s.mu.Unlock()
				return false, nil
			}
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.staging = j.StageID
	s.conversionID = r.ID
	s.stopEncoder = cancel
	encoder := s.state.Encoder
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.staging = ""
		s.conversionID = ""
		s.stopEncoder = nil
		s.conversionProgress = nil
		s.mu.Unlock()
	}()
	pending := j.StageReceipt
	j.StageReceipt = nil
	stage := j.StageID
	percent := j.StagePercent
	j.StageID = ""
	finish := func(outcome, message string) (bool, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.state.Jobs[r.ID].Display.Revision != j.Display.Revision {
			return false, nil
		}
		updateJob(&j, "cancelled", message)
		j.StageOutcome = outcome
		j.StagePercent = percent
		next := s.state
		putJob(&next, r.ID, j)
		return true, s.commit(next)
	}
	record := func(saved processing.Receipt) (bool, error) {
		alternate := installedRelease{File: saved, Tier: j.Installed.Tier, Quality: j.Installed.Quality, CompatibleCopy: true}
		j.Versions = append([]archivedRelease{{Release: alternate, Archived: time.Now().UTC()}}, j.Versions...)
		return finish("imported", "Compatible copy ready in Versions. Original still active. Monitoring paused.")
	}
	// A restart may have interrupted the state commit after the no-replace link.
	// Only recover the exact inode recorded before publication.
	if pending != nil {
		if pending.Health(s.roots.library) == "verified" {
			return record(*pending)
		}
		return finish("import_failed", "Could not verify the interrupted copy. Check the library. Original retained.")
	}
	if !j.canStage() || s.sharedOffline(j) || s.monitorAvailability(ctx, r.Media, j) != "no_match" {
		return finish("import_failed", "Cannot verify control of this file. Original retained.")
	}
	p := j.Installed.File
	local, err := p.InspectStreams(ctx, s.roots.library)
	if err != nil || local.Quality != j.Installed.Quality || !local.RecognizedAudio() {
		return finish("import_failed", "Could not verify resolution and audio. Original retained.")
	}
	review := local.CodecReview()
	if !review.EncodeVideo && review.EncodeAudio == 0 {
		return finish("imported", "Already H.264 and AAC. No copy needed.")
	}
	media := r.Media
	var saved processing.Receipt
	m := processing.Movie{LinkedMovie: j.LinkedMovie, LinkedSeries: media.UseLinkedSeries || j.LinkedSeriesID != "", MovieEdition: media.MovieEdition, FilenameTemplate: media.FilenameTemplate, Report: s.reportConversion, StageID: stage, StageSource: &p, Path: p.Path, Size: p.Size, Receipt: &saved, Title: media.Title, Year: media.Year, TMDBID: media.TMDBID, Season: media.SeasonNumber, Episode: media.EpisodeNumber, EpisodeEnd: media.EpisodeEnd, Shared: s.roots.shared, ReserveBytes: reserve, Transcode: true, ReuseStreams: true, KeepSubtitles: true, Encoder: encoder}
	m.MaxOutputBytes = stageByteLimit(p.Size, percent)
	m.BeforePublish = func() bool { return s.monitorAvailability(ctx, media, j) == "no_match" && ctx.Err() == nil }
	m.StageReady = func(file processing.Receipt) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		job := s.state.Jobs[r.ID]
		if job.StageID != stage || job.Display.Revision != j.Display.Revision {
			return processing.ErrChanged
		}
		job.StageReceipt = &file
		next := s.state
		putJob(&next, r.ID, job)
		return s.commit(next)
	}
	if err := processing.Import(ctx, s.roots.library, s.roots.library, m); err != nil {
		switch err {
		case processing.ErrOutputLimit:
			return finish("import_failed", fmt.Sprintf("Copy exceeded %d%% of the original size. Choose a higher limit in Versions. Original retained.", percent))
		case processing.ErrSpace:
			return finish("import_failed", "Not enough library space. Free space or check the storage reserve, then retry in Versions. Original retained.")
		case processing.ErrConversionCheck:
			return finish("import_failed", "The encoded copy failed verification. Check the source and encoder before retrying. Original retained.")
		case processing.ErrSubtitleCopy:
			return finish("import_failed", "Could not preserve embedded subtitles. Original retained.")
		}
		return finish("import_failed", "Could not stage a copy. Check storage, encoder and subtitle compatibility. Original retained.")
	}
	return record(saved)
}

func movieFileKey(file processing.Receipt) string {
	return catalog.MovieFileKey(file.Path, file.Device, file.Inode, file.Size, file.Modified)
}

func (s *Service) prepareMovieExchange(ctx context.Context, media contract.Media, current, next processing.Receipt, restore bool, proof string) bool {
	c := s.catalog
	if c == nil {
		return false
	}
	in := catalog.MovieExchange{RecoveryProof: proof, TMDBID: media.TMDBID, MovieEdition: media.MovieEdition, Current: movieFileKey(current), Next: movieFileKey(next)}
	if restore {
		folder := filepath.Dir(current.Path)
		if current.LooseMovie() {
			stem := strings.TrimSuffix(filepath.Base(current.Path), filepath.Ext(current.Path))
			in.RestoreItemID = catalog.LibraryItemID("movie", folder, stem)
		} else {
			in.RestoreItemID = catalog.LibraryItemID("movie", filepath.Dir(folder), filepath.Base(folder))
		}
	}
	return in.Current != "" && in.Next != "" && c.callDelegation(ctx, c.delegationClient, c.target.JoinPath("movie-exchange"), "PUT", in, &struct{}{}) == nil && ctx.Err() == nil
}

func (s *Service) recoverBackup(ctx context.Context, r contract.Request, j fulfillmentJob, idx int) (bool, error) {
	j.RecoverBackup = false
	fail := func() (bool, error) {
		status := "cancelled"
		if j.Selection != nil && j.Hash != "" && validImportMode(j.ImportMode) {
			status = "imported"
		}
		return s.saveImport(r.ID, &j, status, "Could not recover the missing video. Check both filenames, the backup and connected managers before retrying.")
	}
	chosen := j.Versions[idx].Release
	operation := processing.Recovery{Missing: j.Installed.File, Backup: chosen.File, Extension: chosen.Extension}
	active, ok := operation.Destination()
	if !ok || s.sharedOffline(j) {
		return fail()
	}
	if !operation.Completed(s.roots.library) {
		check := j
		check.Installed = nil
		check.Restoring = true
		if s.monitorAvailability(ctx, r.Media, check) != "no_match" || ctx.Err() != nil ||
			operation.Missing.Health(s.roots.library) != "missing" || active.Health(s.roots.library) != "missing" || chosen.File.Health(s.roots.library) != "verified" {
			return fail()
		}
		if j.LinkedMovie && !s.prepareMovieExchange(ctx, r.Media, operation.Missing, active, true, "") {
			return fail()
		}
		if ctx.Err() != nil || operation.Apply(s.roots.library) != nil {
			return fail()
		}
	}
	s.catalog.invalidateInventory(ctx)
	j.Versions = slices.Delete(slices.Clone(j.Versions), idx, idx+1)
	for i := range j.Versions {
		if j.Versions[i].Release.Extension == "" {
			j.Versions[i].Release.Extension = filepath.Ext(operation.Missing.Path)
		}
	}
	chosen.File = active
	chosen.Extension = ""
	j.Installed = &chosen
	j.Published = &publication{Library: active}
	resetTransfer(&j)
	return s.saveImport(r.ID, &j, "cancelled", "Recovered "+chosen.Quality+" from a backup. Monitoring paused.")
}
