package discovery

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type importRoots struct {
	remote, downloads, library string
	shared                     bool
}

var downloadTMDB = regexp.MustCompile(`(?i)\{tmdb-([1-9][0-9]{0,9})\}|\[tmdbid-([1-9][0-9]{0,9})\]`)
var movieFileLabel = regexp.MustCompile(`^(.+) ((?:18|19|20)[0-9]{2})(?:$| (?:480|576|720|1080|2160)[pi](?: |$))`)

// Filenames can be opaque. An explicit contradictory provider tag anywhere
// in the mapped path or a contradictory movie filename requires review.
func conflictingDownload(relative string, media contract.Media) bool {
	if media.Kind == "movie" {
		name := filepath.Base(relative)
		if _, _, labelled, _ := medianame.Episode(name); labelled {
			return true
		}
		// Only compare a complete title and year at the end of the stem or
		// immediately before a resolution. Years can be part of the title.
		stem := medianame.Words(strings.TrimSuffix(name, filepath.Ext(name)))
		title := medianame.Words(media.Title)
		if label := movieFileLabel.FindStringSubmatch(stem); label != nil && title != "" && label[1]+" "+label[2] != title {
			if label[1] != title || media.Year != "" && label[2] != media.Year {
				return true
			}
		}
	}
	for _, match := range downloadTMDB.FindAllStringSubmatch(relative, -1) {
		if match[1]+match[2] != strconv.Itoa(media.TMDBID) {
			return true
		}
	}
	return false
}

func (s *Service) ConfigureStorage(storage config.Storage) error {
	if storage.Shared && (!filepath.IsAbs(storage.Downloads) || filepath.Dir(storage.Downloads) == "/" || filepath.Dir(storage.Downloads) != filepath.Dir(storage.Library)) {
		return errors.New("use a dedicated absolute shared data directory")
	}
	if err := s.ConfigureImports(storage.ClientRoot, storage.Downloads, storage.Library); err != nil {
		return err
	}
	s.roots.shared = storage.Shared
	return nil
}

// ConfigureImports is called once before serving. An empty remote path disables imports.
func (s *Service) ConfigureImports(remote, downloads, library string) error {
	if remote == "" {
		return nil
	}
	if !path.IsAbs(remote) || path.Clean(remote) == "/" || downloads == "" || library == "" || filepath.Clean(downloads) == filepath.Clean(library) {
		return errors.New("configure a dedicated absolute client download directory and separate library")
	}
	s.roots = importRoots{remote: path.Clean(remote), downloads: downloads, library: library}
	return nil
}

func validImportMode(mode string) bool {
	return mode == "copy" || mode == "transcode" || mode == "selective"
}

// Advance only the status read. The worker still checks the original client
// binding, transfer ID and import settings, even if automation has changed.
func (s *Service) checkRequestTransfer(id string, revision int) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		j := s.state.Jobs[id]
		if r.Status != "approved" || r.Media.Kind != "movie" || j.Independent || j.Selection == nil || j.Hash == "" || j.Display.Status != "waiting" || j.PollErrors == 0 || j.SpaceHold {
			return contract.Request{}, failure(409, "Only an approved movie with a failed transfer check can be rechecked")
		}
		if revision != j.Display.Revision {
			return contract.Request{}, failure(412, "Refresh the request before checking this transfer")
		}
		if !j.NextAttempt.After(time.Now()) {
			return s.withFulfillmentLocked(r), nil
		}
		j.requestPoll()
		next := s.state
		putJob(&next, id, j)
		if err := s.commit(next); err != nil {
			return contract.Request{}, err
		}
		return s.withFulfillmentLocked(r), nil
	}
	return contract.Request{}, failure(404, "Request not found")
}

func (j *fulfillmentJob) requestPoll() {
	j.NextAttempt = time.Time{}
	updateJob(j, "waiting", "Checking the original transfer")
}

func (s *Service) queueImport(id string, in contract.ImportAction) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.roots.remote == "" {
		return contract.Request{}, failure(409, "Configure the client download root and library mounts before importing")
	}
	if in.KeepSubtitles && in.Mode == "copy" {
		return contract.Request{}, failure(400, "Original quality already retains embedded subtitles.")
	}
	if in.MaxOutputGiB < 0 || in.MaxOutputGiB > 1048576 || in.Mode == "copy" && in.MaxOutputGiB != 0 {
		return contract.Request{}, failure(400, "Set a size limit only for a conversion, up to 1048576 GiB.")
	}
	if !processing.ValidTemplate(in.FilenameTemplate, false) {
		return contract.Request{}, failure(400, "Check the movie filename template")
	}
	if !validImportMode(in.Mode) {
		return contract.Request{}, failure(400, "Choose a processing mode")
	}
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		j := s.state.Jobs[id]
		if r.Status != "approved" || j.Selection == nil || j.Hash == "" {
			return contract.Request{}, failure(409, "A confirmed native movie download is required")
		}
		if j.Display.Revision != in.Revision {
			if in.Revision > 0 && in.Revision < j.Display.Revision && j.Display.FilenameTemplate == in.FilenameTemplate && j.ImportMode == in.Mode && j.MaxOutputGiB == in.MaxOutputGiB && j.KeepSubtitles == in.KeepSubtitles {
				return s.withFulfillmentLocked(r), nil
			}
			return contract.Request{}, failure(412, "Refresh this request before importing")
		}
		if j.MovieSet != nil || j.Restoring || j.ReacquireFolder != 0 {
			return contract.Request{}, failure(409, "Review the recorded movie before retrying restoration.")
		}
		if j.Display.Status != "submitted" && j.Display.Status != "import_failed" {
			return contract.Request{}, failure(409, "This download already has an import job")
		}
		j.Display.FilenameTemplate = in.FilenameTemplate
		j.ImportMode = in.Mode
		j.MaxOutputGiB = in.MaxOutputGiB
		j.KeepSubtitles = in.KeepSubtitles
		j.AutoCopy = false
		j.PollErrors = 0
		j.NextAttempt = time.Time{}
		updateJob(&j, "waiting", "Waiting for the client to finish downloading")
		next := s.state
		putJob(&next, id, j)
		if err := s.commit(next); err != nil {
			return contract.Request{}, err
		}
		return s.withFulfillmentLocked(r), nil
	}
	return contract.Request{}, failure(404, "Request not found")
}

// Only the administrator-configured prefix maps into the read-only downloads
// mount. Client responses cannot set the mapping or choose a local root.
func relativeDownload(remote string, file acquisition.TransferFile) (string, bool) {
	if remote == "" || !acquisition.ValidDownloadMapping(file.DownloadMapping) {
		return "", false
	}
	if file.RemoteDownloadRoot != "" {
		remote = file.RemoteDownloadRoot
	}
	if !path.IsAbs(file.Directory) || strings.TrimRight(file.Directory, "/") != path.Clean(file.Directory) || strings.ContainsAny(file.Directory, "\\\x00") || path.Clean(file.Path) != file.Path || strings.Contains(file.Path, "\\") || !filepath.IsLocal(file.Path) || file.Path == "." {
		return "", false
	}
	dir := path.Clean(file.Directory)
	if dir != remote && !strings.HasPrefix(dir, remote+"/") {
		return "", false
	}
	rel := path.Join(file.DownloadSubfolder, strings.TrimPrefix(strings.TrimPrefix(dir, remote), "/"), file.Path)
	return rel, filepath.IsLocal(rel)
}

// Never hold the state lock during RPC, copying or encoding. Cancellation
// during a poll invalidates its revision before it can start processing.
func (s *Service) saveImport(id string, j *fulfillmentJob, status, message string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Jobs[id].Display.Revision != j.Display.Revision {
		return false, nil
	}
	// An unsuccessful backup recovery can return to the completed transfer.
	previous := s.state.Jobs[id]
	if status == "imported" && previous.Display.Status != "importing" && !previous.RecoverBackup {
		return false, nil
	}
	// Check at the durable transition as well as selection. An admin can
	// pause while the worker is waiting for the download client to respond.
	if status == "importing" {
		if j.conversion() && s.state.Conversions.Paused {
			return false, nil
		}
		if j.conversion() {
			j.Encoder = s.state.Encoder
		}
		if s.state.Reserve.GiB > 0 {
			if s.staging != "" || s.intakeWriting {
				return false, nil
			}
			for otherID, other := range s.state.Jobs {
				if otherID != id && other.Display.Status == "importing" {
					return false, nil
				}
			}
		}
	}
	if status == "monitoring" && j.Upgrade && s.state.approvalCancelled(id) {
		status, message = "cancelled", stoppedUpgrades
	}
	updateJob(j, status, message)
	next := s.state
	putJob(&next, id, *j)
	if status == "imported" && !j.Independent && previous.MovieSet == nil && !previous.Restoring && previous.ReacquireFolder == 0 {
		for _, request := range next.Requests {
			if request.ID == id && request.Status == "approved" && request.Media.Kind == "movie" {
				if j.wantsMovieUpgrades() {
					enrollMovieUpgrade(&next, request, j)
					next.Jobs[id] = *j
				}
				if err := appendRequestEvent(&next, request, "request.imported", j.Display.UpdatedAt); err != nil {
					return false, err
				}
				break
			}
		}
	}
	if err := s.commit(next); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) importOne(ctx context.Context) (bool, error) {
	return s.processImport(ctx, false)
}
func (s *Service) processImport(ctx context.Context, conversion bool) (bool, error) {
	r, j, ok := s.nextImportFor(time.Now(), conversion)
	if !ok {
		return false, nil
	}
	if j.StageID != "" && conversion {
		return s.stageVersion(ctx, r, j)
	}
	if j.SwitchID != "" {
		return s.switchVersion(ctx, r, j)
	}
	fail := func(message string) (bool, error) { return s.saveImport(r.ID, &j, "import_failed", message) }
	if j.Display.Status == "importing" {
		if p := j.ExtensionPending; p != nil {
			if !p.Swap.Recover(s.roots.library) {
				return fail("Filename change interrupted. Inspect both filenames and hidden backups before retrying the original transfer.")
			}
			s.catalog.invalidateInventory(ctx)
			j.archive(p.Swap.Backup)
			j.Published = &publication{Library: p.Swap.Incoming, Download: *j.ExtensionSource, MovieFolderInode: p.Folder}
			status, summary := j.recordImport(p.Swap.Incoming)
			return s.saveImport(r.ID, &j, status, summary)
		}
		return fail("Processing was interrupted. Check the library before retrying.")
	}
	if s.roots.remote == "" || j.Selection == nil || s.catalog == nil || s.acquisition == nil {
		return fail("Check the download and library configuration.")
	}
	if !matchesRequestQuality(r.RequestQuality, j.Selection.Quality) {
		return fail("The selected video does not match the requested quality.")
	}
	j.SpaceHold = false
	if j.MovieSet != nil {
		return s.repairMoviePart(ctx, r, j)
	}
	lookup := importTransfer(r, j)
	var file acquisition.TransferFile
	lookupErr := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("completion"), "POST", lookup, &file)
	if lookupErr != nil {
		file.Status = "unavailable"
	}
	var reviewed *processing.Receipt
	if file.Status == "ambiguous" && len(file.Videos) > 1 {
		if j.VideoKey != "" {
			for _, candidate := range s.videoCandidates(ctx, r, j, file) {
				if candidate.option.Key == j.VideoKey {
					if len(candidate.parts) > 0 {
						return s.importMovieSet(ctx, r, j, candidate.parts)
					}
					file = candidate.file
					reviewed = &candidate.source
					break
				}
			}
		}
		if len(j.MovieSources) > 0 {
			return fail("The reviewed movie set changed. Verify every part in the original Deluge transfer before retrying.")
		}
		if reviewed == nil && j.allowsVideoReview() {
			j.Display.CanChooseVideo = true
			return fail("Multiple videos in the completed torrent. Choose the file to import.")
		}
	}
	if (file.Status == "ready" || file.Status == "archive") && j.VideoKey != "" && reviewed == nil {
		return fail("The reviewed torrent files changed. Check the original download before retrying.")
	}
	if j.ManualSource != nil {
		if file.Status != "ready" && file.Status != "unavailable" {
			return fail("The reviewed Deluge video is no longer complete. Check the transfer before retrying.")
		}
		reviewed = j.ManualSource
	}
	j.observeTransfer(file, time.Now().UTC())
	if file.Status != "unavailable" {
		j.PollErrors = 0
	}
	switch file.Status {
	case "unavailable", "waiting":
		message := "Waiting for the client to finish downloading"
		if file.Status == "unavailable" {
			// The client already accepted this transfer. Only retry the
			// idempotent status lookup, retaining the original binding and ID.
			j.PollErrors = min(8, j.PollErrors+1)
			delay := min(time.Hour, 30*time.Second<<(j.PollErrors-1))
			j.NextAttempt = time.Now().UTC().Add(delay + time.Duration(rand.IntN(15))*time.Second)
			message = "Client or transfer unavailable. Retrying the original transfer check."
			if lookupErr != nil {
				message = "Acquisition service unavailable. Retrying the original transfer check."
			}
			return s.saveImport(r.ID, &j, "waiting", message)
		}
		if file.Paused {
			message = "Paused in the download client. Resume there to continue. Cask will keep checking this transfer."
		} else if j.stalled() {
			if j.ReplaceStall && j.canArmStall() {
				j.replace(true)
				return s.saveImport(r.ID, &j, "monitoring", stallRetryMessage)
			}
			message = "No progress for two hours. Check the transfer in your client."
			if j.ReplaceStall && j.packStallEligible() {
				pending := j
				updateJob(&pending, "waiting", message)
				if _, err := s.startPackReplacement(ctx, r.ID, contract.PackReplacementWrite{}, &pending); err == nil {
					return true, nil
				}
				message = "Pack recovery pending. Checking for a shared stall and verifying missing episodes."
			}
		}
		j.NextAttempt = time.Now().Add(30*time.Second + time.Duration(rand.IntN(10))*time.Second)
		return s.saveImport(r.ID, &j, "waiting", message)
	case "changed":
		return fail("The download client has changed. Check the transfer manually.")
	case "failed":
		if j.AutoReplace && j.PackGroup != "" && !j.Restoring && j.PackRetries < automaticLimit {
			return s.packDownloadFailed(ctx, r.ID, j)
		}
		if j.AutoReplace && j.eligibleRelease() && (len(j.Excluded)+j.AllowedCount) < automaticLimit {
			j.replace(true)
			return s.saveImport(r.ID, &j, "monitoring", "Client reported failure. Searching for a different release shortly.")
		}
		return fail(clientFailureMessage)
	case "archive_disabled":
		return fail("This Deluge download contains an archive. Unpacking is disabled. Set a video size limit on the client for future downloads.")
	case "archive_ambiguous":
		return fail("Expected one ZIP or one complete RAR set in the Deluge download. Check for missing volumes or multiple archives.")
	case "ready", "archive":
	default:
		if r.Media.MovieEdition != "" {
			return fail("Expected one completed video labelled with the movie title, year and selected edition. Review the download.")
		}
		return fail("Expected one complete MKV, MP4, M4V or WebM video. Check for missing files or multiple main videos.")
	}
	downloads := s.roots.downloads
	relative, valid := relativeDownload(s.roots.remote, file)
	if file.Usenet {
		downloads, relative, file.Size, valid = s.usenetVideo(file, medianame.VideoTarget{MovieEdition: lookup.MovieEdition, MovieTitle: lookup.MovieTitle, MovieYear: lookup.MovieYear, Season: lookup.Season, Episode: lookup.Episode, Absolute: lookup.Absolute})
		if !valid {
			return fail("Check the completed Usenet job and path mapping. Expected one matching video outside sample folders, within four subfolders and 1,024 entries, without symlinks.")
		}
	}
	if !valid {
		return fail("The download is outside the configured download root. Check the path mapping.")
	}
	assignment, assignedSource := j.assignedVideo()
	if assignment != "" && (file.Status != "ready" || assignedSource == nil || file.Usenet) {
		return fail("The assigned Deluge video changed. Review the transfer.")
	}
	if file.Status == "archive" {
		if conflictingDownload(relative, r.Media) {
			return fail("The archive identifies a different title. Check the original transfer.")
		}
	} else if reason := j.videoConflict(r, file.Path, relative); reason != "" {
		return fail(reason)
	}
	// Transfers can outlive the availability check that authorized submission.
	switch s.monitorAvailability(ctx, r.Media, j) {
	case "link_changed":
		return fail("Cannot verify the linked library item. Review the match in Library before retrying.")
	case "on_server", "managed":
		if j.PackGroup != "" && !j.Restoring && !j.Upgrade && len(j.Excluded)+j.AllowedCount == 0 {
			return s.saveImport(r.ID, &j, "available", "Episode appeared in a connected library or manager. Skipped the import.")
		}
		return fail("Another library or manager now has this title. Check it before retrying.")
	case "no_match":
	default:
		return fail("Cannot verify the library or original file. Check connections and retry.")
	}
	template := r.Media.FilenameTemplate
	if !j.Independent {
		template = j.Display.FilenameTemplate
	}
	m := processing.Movie{ReviewedSource: reviewed, LinkedMovie: j.LinkedMovie, LinkedSeries: r.Media.UseLinkedSeries || j.LinkedSeriesID != "", MovieEdition: r.Media.MovieEdition, FilenameTemplate: template, ReserveBytes: uint64(s.reserve().GiB) << 30, EpisodeEnd: r.Media.EpisodeEnd, Shared: s.roots.shared, Season: r.Media.SeasonNumber, Episode: r.Media.EpisodeNumber, Title: r.Media.Title, Year: r.Media.Year, TMDBID: r.Media.TMDBID, Path: relative, Size: file.Size, Transcode: j.conversion(), ReuseStreams: j.ImportMode == "selective"}
	m.RequiredAudioLanguages, valid = s.importLanguages(ctx, r.Media, j.Rule)
	if !valid {
		return fail(missingAudioLanguage)
	}
	var receipt, source, backup processing.Receipt
	var folderInode uint64
	if !j.Restoring || j.Published != nil && j.Published.MovieFolderInode != 0 || j.LinkedMovie || !j.Independent {
		m.MovieFolderInode = &folderInode
	}
	m.Receipt = &receipt
	m.Source = &source
	if j.ManualSource != nil || assignment != "" || r.RequestQuality != "" {
		m.VerifiedQuality = j.Selection.Quality
	}
	if assignment != "" {
		m.AssignedEdition = r.Media.MovieEdition != ""
		m.ReviewedSource = assignedSource
	}
	if j.ReacquireFolder != 0 {
		if j.Published == nil || j.Selection == nil {
			return fail("Missing original video record.")
		}
		m.VerifiedQuality = j.Selection.Quality
		m.Restore = &j.Published.Library
		m.ReacquireFolder = j.ReacquireFolder
		m.NormalizeRelease = j.recoveryOnly()
		folderInode = j.ReacquireFolder
		if j.ExtensionApproved {
			m.ApprovedSource = j.ExtensionSource
		}
	} else if j.Restoring {
		if j.Published == nil {
			return fail("Missing original file record. Check the library.")
		}
		folderInode = j.Published.MovieFolderInode
		source = j.Published.Download
		m.Restore = &j.Published.Library
	}
	if j.Upgrade || j.wantsMovieUpgrades() {
		// The first import becomes the baseline for every later comparison.
		m.VerifiedQuality = j.Selection.Quality
		if j.ReacquireFolder == 0 && j.Installed != nil {
			if len(j.Versions) >= backupLimit {
				return fail(backupsFull)
			}
			if !j.improves(j.Selection.Quality, j.SelectedScore) {
				return fail("The release is no longer an upgrade.")
			}
			m.Previous = &j.Installed.File
			m.Backup = &backup
			m.PreviousQuality = j.Installed.Quality
		}
	}
	message := "Copying video to the library"
	if file.Status == "archive" {
		message = "Unpacking and verifying the selected video"
	} else if m.ReuseStreams {
		message = "Preparing MKV and reusing H.264 and AAC tracks"
	} else if m.Transcode {
		message = "Converting movie to H.264 and AAC"
	} else if m.Shared {
		message = "Hardlinking video into the library"
	}
	if saved, err := s.saveImport(r.ID, &j, "importing", message); err != nil || !saved {
		return saved, err
	}
	if m.Transcode {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		s.mu.Lock()
		s.conversionID = r.ID
		s.stopEncoder = cancel
		s.mu.Unlock()
		m.Encoder = j.Encoder
		m.KeepSubtitles = j.KeepSubtitles
		m.MaxOutputBytes = uint64(j.MaxOutputGiB) << 30
		// Progress is ephemeral. Do not rewrite state or advance the job revision
		// on each FFmpeg report. The worker waits for stderr to drain before return.
		m.Report = s.reportConversion
		defer func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.stopEncoder = nil
			s.conversionID = ""
			s.conversionProgress = nil
		}()
	}
	// Even direct hardlinks can wait on stream inspection. Check for new
	// manager and library conflicts immediately before publication.
	var blocked, mappingChanged, linkChanged bool
	m.BeforePublish = func() bool {
		if lookup.BoxTitleKey != "" && medianame.BoxFileTitle(relative).Matches(lookup.BoxTitleKey, lookup.Episode) {
			if _, err := s.bundle(ctx, r.Media, contract.Season{}, time.Now()); err != nil {
				mappingChanged = true
				return false
			}
		}
		if assignment != "" && (!s.verifyAssignment(ctx, r.Media, assignment, file.Path, relative) || ctx.Err() != nil) {
			mappingChanged = true
			return false
		}
		if r.Media.Daily {
			season, err := s.season(ctx, r.Media.TMDBID, r.Media.SeasonNumber)
			snapshot := r.Media
			// A date-only file can become ambiguous during a transfer.
			// Compare the resolved identity without changing the selected job.
			if err != nil || !setDailyPart(season, &snapshot) || snapshot.DailyPart != r.Media.DailyPart ||
				snapshot.DailyTitle != r.Media.DailyTitle || snapshot.DailyEpisodeID != r.Media.DailyEpisodeID {
				mappingChanged = true
				return false
			}
		}
		availability := s.monitorAvailability(ctx, r.Media, j)
		linkChanged = availability == "link_changed"
		blocked = availability != "no_match"
		return !blocked && ctx.Err() == nil && (!m.Transcode || s.claimPublication(r.ID, j.Display.Revision))
	}
	if j.LinkedMovie {
		m.PrepareExchange = func(current, next processing.Receipt) bool {
			proof := ""
			if j.linkedRecovery() {
				proof = j.Published.MovieRecoveryProof
			}
			linkChanged = !s.prepareMovieExchange(ctx, r.Media, current, next, j.Restoring || j.ReacquireFolder != 0, proof)
			return !linkChanged
		}
	}
	if m.Previous != nil && j.Independent && j.Upgrade {
		m.NormalizeRelease = j.Adopted
		if j.ExtensionApproved {
			m.ApprovedSource = j.ExtensionSource
		}
		m.AutoExtension = j.AutoExtension && !j.ExtensionApproved && j.ImportMode == "copy" && !j.Restoring && j.ReacquireFolder == 0 && j.StageID == ""
		m.ChangeReady = func(swap processing.ExtensionSwap) bool {
			if ctx.Err() != nil {
				return false
			}
			pending := j
			sameExtension := filepath.Ext(swap.Current.Path) == filepath.Ext(swap.Incoming.Path)
			if (m.AutoExtension || m.NormalizeRelease && sameExtension && !j.ExtensionApproved) && source.Sample != "" {
				// Persist the same exact source and swap journal as a reviewed change.
				pending.ExtensionApproved = true
				pending.ExtensionSource = &source
			} else if !j.ExtensionApproved || j.ExtensionSource == nil || source != *j.ExtensionSource {
				return false
			}
			pending.ExtensionPending = &pendingExtension{Swap: swap, Folder: folderInode}
			saved, err := s.saveImport(r.ID, &pending, "importing", "Publishing the new filename and retaining the original")
			if err != nil || !saved {
				return false
			}
			j = pending
			return ctx.Err() == nil
		}
	}
	videoExt := strings.ToLower(filepath.Ext(relative))
	if file.Status == "archive" {
		var password string
		if !j.Usenet && (videoExt == ".rar" || videoExt == ".zip") {
			var valid bool
			password, valid = s.archivePassword(j.Hash)
			if !valid {
				return fail("Check the local archive password file for this torrent and retry.")
			}
		}
		a, err := processing.UnpackWithPassword(ctx, downloads, s.roots.library, relative, file.Size, file.ArchivePartSizes, file.ArchiveLimitGiB, m.ReserveBytes, password, func(member string) bool { return archiveMatch(r, member) })
		switch err {
		case nil:
			defer a.Close()
		case processing.ErrArchiveMatch:
			return fail("Expected one video labelled with the selected movie and year or the requested series and episode inside the archive.")
		case processing.ErrArchivePassword:
			return fail("Could not unlock or verify the archive. Check discovery/archive-passwords for this torrent and verify the download before retrying.")
		case processing.ErrSolidLimit:
			return fail("This solid RAR set exceeds the 128 GiB decoding limit. The original archive is intact.")
		case processing.ErrArchiveLimit:
			return fail("The unpacked video exceeds the Deluge client limit. The original archive is intact.")
		case processing.ErrSpace:
			if m.ReserveBytes != 0 {
				return true, s.holdForSpace(r.ID, j, "waiting", capacityLow)
			}
			return fail("Not enough library space to unpack this video. Free space and retry the original transfer.")
		case processing.ErrSource:
			return fail("The archive is missing or changed. Check the downloads mount and retry.")
		case processing.ErrOutput:
			return fail("Cannot stage the video. Check library space and write access.")
		default:
			return fail("Cannot unpack this archive. Check for damage, encryption, unsafe entries or unsupported volumes.")
		}
		m.Archive = a
		m.VerifiedQuality = j.Selection.Quality
		videoExt = strings.ToLower(path.Ext(a.Member))
		if j.ExtensionApproved && j.ExtensionVideoExt != videoExt {
			return fail("The archived video extension changed. Review the original download.")
		}
	}
	err := processing.Import(ctx, downloads, s.roots.library, m)
	if mappingChanged && assignment != "" {
		return fail("The assigned episode changed or could not be verified. Check the season before retrying.")
	}
	if mappingChanged && numberedDaily(r.Media) {
		return fail("Cannot verify the numbered broadcast against its original TMDB episode. Nothing was published.")
	}
	if mappingChanged && lookup.BoxTitleKey != "" {
		return fail("Could not verify the original episode title and season. Nothing was published. Review the pack before retrying.")
	}
	if mappingChanged && r.Media.DailyMapping == nil {
		return fail("Cannot verify the original broadcast date and episode labels. Nothing was published. Review the current schedule before retrying.")
	}
	if mappingChanged {
		return fail("Could not verify the reviewed same-day broadcasts. Nothing was published. Check the part assignments before retrying.")
	}
	if linkChanged {
		return fail("The linked library item changed during processing. Nothing was published. Review the match in Library.")
	}
	if blocked {
		return fail("Library or manager availability changed or could not be verified during processing. Nothing was published. Review before retrying.")
	}
	switch err {
	case processing.ErrExtension:
		if !j.Independent {
			j.Usenet = file.Usenet
		}
		j.ExtensionSource = &source
		j.ExtensionVideoExt = videoExt
		if j.ReacquireFolder != 0 {
			return fail("Replacement uses a different extension. Review the change before publishing.")
		}
		return fail("Verified upgrade changes the extension from " + filepath.Ext(j.Installed.File.Path) + " to " + videoExt + ". Review the change before replacing the file.")
	case processing.ErrAudioLanguage:
		return fail("Could not verify every required audio language (" + m.RequiredAudioLanguages + "). Nothing was published. Check the audio tags or choose another release. Commentary does not count.")
	case processing.ErrAudio:
		if j.ReacquireFolder != 0 {
			return fail("The replacement has no recognized main audio track. Choose another release.")
		}
		return fail("The upgrade has no recognized non-commentary audio track. Original retained. Choose another release.")
	case processing.ErrQuality:
		return fail("Could not verify the downloaded video at the selected resolution. Nothing was published.")
	case processing.ErrBaseline:
		return fail("Cannot verify the existing video at its recorded resolution. Original retained. Review the file before retrying.")
	case processing.ErrChanged:
		return fail("Original file or extension changed. Check the library before retrying.")
	case processing.ErrExchange:
		return fail("The library could not swap files atomically. Original retained.")
	case nil:
		s.catalog.invalidateInventory(ctx)
		// If the download was already hardlinked to the original, Catalog
		// kept the initial match without recording a new pair of file keys.
		var proof string
		if j.linkedRecovery() && j.LinkedMovie && movieFileKey(j.Published.Library) == movieFileKey(receipt) {
			proof = j.Published.MovieRecoveryProof
		}
		j.Published = &publication{SelectedDeluge: lookup.SelectedDeluge, MovieRecoveryProof: proof, RecoveredLink: j.linkedRecovery(), ManualIdentity: assignment, SeasonPack: j.fromSeasonPack(), Library: receipt, Download: source, MovieFolderInode: folderInode, Usenet: file.Usenet}
		j.Restoring = false
		if j.ReacquireFolder != 0 {
			j.ReacquireFolder = 0
			j.LostTorrent = nil
			j.Versions = slices.Clone(j.Versions)
			for i := range j.Versions {
				if j.Versions[i].Release.Extension == "" {
					j.Versions[i].Release.Extension = filepath.Ext(m.Restore.Path)
				}
			}
		}
		if j.Upgrade && j.PackGroup != "" {
			return s.saveImport(r.ID, &j, "imported", "Verified episode. Waiting for other monitors to attach to the pack before starting upgrades.")
		}
		if j.Upgrade {
			if backup.Inode != 0 {
				j.archive(backup)
			}
			status, summary := j.recordImport(receipt)
			saved, err := s.saveImport(r.ID, &j, status, summary)
			if saved && err == nil && backup.Inode != 0 {
				s.rotateAfterUpgrade(ctx, r.ID, j)
			}
			return saved, err
		}
		if m.Transcode {
			return s.saveImport(r.ID, &j, "imported", "Verified H.264 video and audio track layout. Saved MKV and preserved the download.")
		}
		if m.Archive != nil {
			return s.saveImport(r.ID, &j, "imported", "Verified and unpacked the video. The original archive was preserved for seeding.")
		}
		if m.Shared && !m.Transcode {
			return s.saveImport(r.ID, &j, "imported", "Hardlinked to the library. Both names share the same file.")
		}
		return s.saveImport(r.ID, &j, "imported", "Video saved in the library. The download was preserved.")
	case processing.ErrSpace:
		if m.ReserveBytes != 0 {
			return true, s.holdForSpace(r.ID, j, "waiting", capacityLow)
		}
		return fail("Not enough free space to copy the video. Free space and retry the original transfer.")
	case processing.ErrLinkDenied:
		return fail("Hardlink permission denied. Check the download owner, Cask's user and group, and library write access. Retry after fixing permissions. No copy was made.")
	case processing.ErrLink:
		return fail("Could not hardlink. Check the shared mount, hardlink support and permissions. No copy was made.")
	case processing.ErrExists:
		return fail("The destination already exists. No file was replaced.")
	case processing.ErrSource:
		return fail("Source missing or changed. Check the downloads mount and file size.")
	case processing.ErrOutputLimit:
		return fail("Conversion exceeded the selected size limit. The download is intact. Retry with a larger limit or keep the original.")
	case processing.ErrSubtitleCopy:
		return fail("Could not retain the embedded subtitle tracks in MKV. Keep original quality to preserve every stream.")
	case processing.ErrConversionCheck:
		return fail("Could not verify the converted video and audio tracks. Nothing was published. Try copying the original.")
	case processing.ErrEncode:
		if m.KeepSubtitles {
			return fail("Conversion failed with subtitle copying enabled. Check the encoder and MKV compatibility or keep original quality.")
		}
		if m.Encoder != "" && m.Encoder != "cpu" {
			return fail("Hardware conversion failed. Check device access or select CPU under Conversions before retrying. Original preserved.")
		}
		return fail("FFmpeg could not convert this video. Try copying the original.")
	default:
		return fail("Could not publish this file. Check available space, permissions and hard link support.")
	}
}

// One local worker bounds disk and CPU usage independently of fulfillment.
func (s *Service) RunImports(ctx context.Context) {
	done := make(chan struct{})
	go func() { defer close(done); s.importWorker(ctx, true) }()
	s.importWorker(ctx, false)
	<-done
}
func (s *Service) importWorker(ctx context.Context, conversion bool) {
	for ctx.Err() == nil {
		processed, err := s.processImport(ctx, conversion)
		if !conversion && ctx.Err() == nil && err == nil {
			local, localErr := s.importLocal(ctx)
			processed, err = processed || local, localErr
		}
		if err != nil {
			slog.Warn("could not save import state")
		} else if processed {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (s *Service) checkStorage() contract.StorageCheck {
	if s.roots.remote == "" {
		return contract.StorageCheck{Cleanup: true}
	}
	return processing.CheckStorage(s.roots.downloads, s.roots.library, s.roots.shared)
}
func (s *Service) sharedOffline(j fulfillmentJob) bool {
	return s.roots.shared && (j.ReacquireFolder != 0 || j.Rule != nil && j.Rule.CopyToLibrary) && !processing.RootsAvailable(s.roots.downloads, s.roots.library)
}

func (s *Service) reportConversion(p processing.Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conversionProgress = &contract.ConversionProgress{Seconds: p.Seconds, Duration: p.Duration, Speed: p.Speed}
}

func (j fulfillmentJob) extensionChange() string {
	if j.ReacquireFolder == 0 && (!j.Independent || !j.Upgrade || j.Installed == nil) || j.ExtensionSource == nil || j.ExtensionSource.Sample == "" || j.Display.Status != "import_failed" || j.ImportMode != "copy" || j.Selection == nil || j.Hash == "" {
		return ""
	}
	ext := j.ExtensionVideoExt
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(j.ExtensionSource.Path))
	}
	if !processing.VideoExtension(ext) || j.ReacquireFolder == 0 && ext == filepath.Ext(j.Installed.File.Path) || j.ReacquireFolder != 0 && (j.Published == nil || ext == filepath.Ext(j.Published.Library.Path)) {
		return ""
	}
	return strings.TrimPrefix(ext, ".")
}

// A detached fallback still needs the episode coordinates to restore its
// original file from the season torrent. New downloads remain individual.
func (j fulfillmentJob) fromSeasonPack() bool {
	return j.PackGroup != "" || j.Restoring && j.Published != nil && j.Published.SeasonPack
}

func importTransfer(r contract.Request, j fulfillmentJob) acquisition.TransferLookup {
	lookup := acquisition.TransferLookup{ClientBinding: j.ClientBinding, Hash: j.Hash, ClientID: j.Selection.ClientID, ClientRevision: j.Selection.ClientRevision}
	lookup.SelectedDeluge = j.ManualSource != nil || j.Restoring && j.Published != nil && j.Published.SelectedDeluge
	// Manual reviews bind to the original list of files. Do not narrow
	// it to one edition before verifying the operator's video key.
	if assigned, _ := j.assignedVideo(); r.Media.Kind == "movie" && !lookup.SelectedDeluge && len(j.MovieSources) == 0 && assigned == "" {
		lookup.MovieEdition, lookup.MovieTitle, lookup.MovieYear = r.Media.MovieEdition, r.Media.Title, r.Media.Year
	}
	if j.fromSeasonPack() {
		lookup.Season = r.Media.SeasonNumber
		lookup.Episode = r.Media.EpisodeNumber
		if p := r.Media.PackSpan; p != nil && p.MatchTitles {
			lookup.BoxTitleKey = p.TitleKey
		}
		if r.Media.AbsoluteStart > 0 {
			lookup.Absolute = absoluteNumber(r.Media)
		}
	}
	if j.Rule != nil {
		lookup.ClientBinding = j.Rule.ClientFor(j.Usenet)
	}
	return lookup
}

func archiveMatch(r contract.Request, member string) bool {
	if importConflict(r, member) != "" {
		return false
	}
	base := path.Base(member)
	stem := medianame.Words(strings.TrimSuffix(base, path.Ext(base)))
	title := medianame.Words(indexerTitle(r.Media))
	if r.Media.Kind == "movie" {
		title = medianame.Words(r.Media.Title) + " " + r.Media.Year
		return r.Media.Year != "" && strings.HasPrefix(stem+" ", title+" ")
	}
	if r.Media.AbsoluteStart > 0 || r.Media.Daily && !numberedDaily(r.Media) {
		// importConflict already matched the full series and episode identity.
		return true
	}
	prefix := medianame.EpisodePrefix(base)
	return title != "" && (prefix == title || prefix == title+" "+r.Media.Year)
}

func importConflict(r contract.Request, relative string) string {
	if splitMovieFile(r.Media, relative) {
		return "One movie part cannot be imported as the whole film. Check the completed set."
	}
	if r.Media.MovieEdition != "" && !medianame.EditionPath(filepath.ToSlash(relative), r.Media.Title, r.Media.Year, r.Media.MovieEdition) {
		return "The video filename must identify the selected movie, year and edition. Review the download manually."
	}
	if conflictingDownload(relative, r.Media) {
		return "The download identifies a different title or media type. Check the original transfer before retrying."
	}
	if r.Media.AbsoluteStart > 0 {
		title, number, _, ok := medianame.Absolute(path.Base(relative))
		if !ok || title != medianame.Words(indexerTitle(r.Media)) || number != absoluteNumber(r.Media) {
			return "The video filename does not match the series and absolute episode number. Review the download manually."
		}
	} else if r.Media.DailyTitle != "" {
		if _, ok := medianame.DailyNamed(path.Base(relative), indexerTitle(r.Media), r.Media.Year, r.Media.ReleaseDate, r.Media.DailyTitle); !ok {
			return "The video filename must include the series, air date and exact episode title. Review the download manually."
		}
	} else if r.Media.Daily && !numberedDaily(r.Media) {
		if _, ok := medianame.DailyRelease(path.Base(relative), indexerTitle(r.Media), r.Media.Year, r.Media.ReleaseDate, r.Media.DailyPart, r.Media.SeasonNumber, r.Media.EpisodeNumber, r.Media.EpisodeEnd); !ok {
			return "The video filename does not match the series, air date or required part or episode range. Review the download manually."
		}
	} else if r.Media.EpisodeEnd > 0 {
		span, ok := medianame.Combined(path.Base(relative))
		if !ok || span.Season != r.Media.SeasonNumber || span.First != r.Media.EpisodeNumber || span.Last != r.Media.EpisodeEnd {
			return "The video does not cover the exact episode range. Review the download manually."
		}
	} else if r.Media.Kind == "series" {
		season, episode, _, exact := medianame.Episode(path.Base(relative))
		if !exact || season != r.Media.SeasonNumber || episode != r.Media.EpisodeNumber {
			return "The video filename does not identify the selected episode. Review the download manually."
		}
	}
	return ""
}
