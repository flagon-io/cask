package discovery

import (
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type delugeMatch struct {
	followRevision int
	direct         bool
	assignment     string
	option         contract.DelugeImportOption
	job            fulfillmentJob
	media          contract.Media
	file           acquisition.TransferFile
	requestStamp   string
	requestID      string
	episodes       []contract.Episode
}

// Only unassigned approvals may use a manually selected completed file.
// A delegation or even a paused fulfillment must keep its original owner.
func (st state) acceptsDelugeRequest(r contract.Request, now time.Time) bool {
	_, assigned := st.Jobs[r.ID]
	return !assigned && r.Status == "approved" && r.Media.Kind == "movie" && r.Season == nil && movieYear.MatchString(r.Media.Year) &&
		released(r.Media, now) && !getRoute(st, "movie").Enabled && !st.blocks(r.Media) && !monitorsTitle(st, r.Media)
}

func (st state) acceptsDeluge(r contract.Request, j fulfillmentJob, binding string, now time.Time) bool {
	return j.Independent && j.Display.Native && (j.Display.Status == "monitoring" || j.Display.Status == "cancelled") &&
		j.Rule != nil && j.Rule.CopyToLibrary && (!j.Upgrade || len(j.Rule.QualityTiers) == 0) && j.Rule.ClientFor(false) == binding && j.Selection == nil &&
		j.Hash == "" && j.Installed == nil && j.Published == nil && j.PackGroup == "" && j.PackTrial == "" &&
		j.ReacquireFolder == 0 && !j.Restoring && !j.Display.ReleaseHold && released(r.Media, now) &&
		!getRoute(st, r.Media.Kind).Enabled && !st.blocks(r.Media) && st.allowsMonitoredImport(r.Media)
}

func (st state) allowsMonitoredImport(m contract.Media) bool {
	if m.Kind == "movie" {
		return movieStatus(st, m) == ""
	}
	for _, r := range st.Requests {
		if sameTitle(r.Media, m) && seasonRequested(r, m.SeasonNumber) && (r.Status == "pending" || r.Status == "approved") && !st.seriesApproval(r) {
			return false
		}
	}
	return true
}

// Only a fresh lookup of an opaque Activity row can supply client details.
// Match exact filenames before probing any video in the download mount.
func (s *Service) reviewTransfer(ctx context.Context, in contract.DelugeTransfer, title *contract.DelugeTitle, review *contract.DelugeImportReview, choices []contract.DelugeImportChoice) ([]delugeMatch, error) {
	if !ident.ValidV7(in.ClientID) || !validBinding.MatchString(in.TransferID) {
		return nil, failure(400, "Select a Deluge transfer in Activity.")
	}
	if s.catalog == nil || s.acquisition == nil || s.roots.remote == "" || !processing.RootsAvailable(s.roots.downloads, s.roots.library) {
		return nil, failure(503, "Check the download and library mounts and connected services.")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var row acquisition.DelugeSnapshot
	if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("existing-deluge"), "POST", in, &row); err != nil {
		return nil, failure(409, "Cannot verify the completed transfer. Refresh Activity and check Deluge.")
	}
	scope, err := s.delugeScope(ctx, title)
	if err != nil {
		return nil, err
	}
	matches, err := s.matchDelugeFiles(ctx, scope, in, row)
	if err != nil || review == nil && !slices.ContainsFunc(choices, func(c contract.DelugeImportChoice) bool { return c.Assignment != "" }) {
		return matches, err
	}
	manual, err := s.assignDeluge(ctx, scope, in, row, review, choices, matches)
	return append(matches, manual...), err
}

var delugeSeasonFolder = regexp.MustCompile(`^(.*) (?:s|season )([0-9]{1,3})(?: |$)`)

// An episode with no show name can use Show.S02/ or Show/Season 02/
// inside the torrent. Never infer a show from a client mapping or save path.
func delugeEpisodeFolder(file string) string {
	base := path.Base(file)
	if medianame.EpisodePrefix(base) != "" {
		return ""
	}
	span, exact := delugeSpan(base)
	if !exact {
		return ""
	}
	dir := path.Dir(file)
	if n, ok := medianame.BoxSeason(path.Base(dir)); ok {
		root, _, nested := strings.Cut(dir, "/")
		if !nested || n != span.Season || strings.Count(dir, "/") != 1 || medianame.AncillaryVideo(file) {
			return ""
		}
		return medianame.Words(root)
	}
	parts := delugeSeasonFolder.FindStringSubmatch(medianame.Words(path.Base(dir)))
	if parts == nil {
		return ""
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil || n != span.Season {
		return ""
	}
	return parts[1]
}

func delugeFileMatch(r contract.Request, relative, folder string) bool {
	if archiveMatch(r, relative) {
		return true
	}
	if folder == "" || r.Media.Kind != "series" || r.Media.AbsoluteStart > 0 || r.Media.Daily || r.Media.DailyTitle != "" || importConflict(r, relative) != "" {
		return false
	}
	title := medianame.Words(indexerTitle(r.Media))
	return title != "" && (folder == title || folder == title+" "+r.Media.Year)
}

func (s *Service) matchDelugeFiles(ctx context.Context, st delugeScope, in contract.DelugeTransfer, row acquisition.DelugeSnapshot) ([]delugeMatch, error) {
	lookup, file := row.Lookup, row.File
	if lookup.ClientID != in.ClientID || lookup.ClientRevision < 1 || !validBinding.MatchString(lookup.ClientBinding) || !validTorrentHash.MatchString(lookup.Hash) || acquisition.ObservationID(in.ClientID, lookup.Hash) != in.TransferID || file.Usenet {
		return nil, failure(409, "The client or transfer changed. Refresh Activity.")
	}
	videos := file.Videos
	if file.Status == "ready" {
		videos = []acquisition.TorrentVideo{{Path: file.Path, Name: row.Filename, Size: file.Size}}
	} else if file.Status != "ambiguous" || len(videos) < 2 || len(videos) > acquisition.MaxDelugeVideos {
		return nil, failure(409, fmt.Sprintf("Select a completed transfer with up to %d videos.", acquisition.MaxDelugeVideos))
	}
	now := time.Now().UTC()
	candidates := st.candidates(lookup.ClientBinding, now)
	seasons := delugeSeasons{}
	lineups := st.watchLineups
	if lineups == nil {
		lineups = map[int][]int{}
	}
	st.watchLineups = lineups
	if st.looseEpisodes == nil {
		st.looseEpisodes = map[int]map[string]looseEpisode{}
	}
	st.namedEpisodes = map[[2]int]map[string]contract.Episode{}
	var out []delugeMatch
	if len(videos) > 1 {
		for _, candidate := range candidates {
			m, ok, err := s.delugeMovieSet(ctx, st, in, row, candidate)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, m)
				if len(out) > 50 {
					return nil, failure(409, "Too many matching movie sets. Check overlapping requests.")
				}
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	type target struct {
		r                     contract.Request
		request               bool
		episodes              []contract.Episode
		matched               contract.Episode
		airDate, dateIdentity string
	}
	type inspection struct {
		video    acquisition.TorrentVideo
		file     acquisition.TransferFile
		relative string
		targets  []target
		local    processing.LocalFile
	}
	var probes []inspection
	total := 0
	for _, v := range videos {
		single := file
		single.Status, single.Path, single.Size, single.Videos = "ready", v.Path, v.Size, nil
		relative, ok := relativeDownload(s.roots.remote, single)
		if !ok || v.Name == "" || v.Size <= 0 {
			if st.automatic {
				return nil, failure(409, "Cannot map a completed video.")
			}
			continue
		}
		var targets []target
		folder := delugeEpisodeFolder(v.Path)
		label := medianame.Words(path.Base(v.Path)) + " "
		root, _, _ := strings.Cut(v.Path, "/")
		root = medianame.Words(root) + " "
		_, _, numbered, _ := medianame.Episode(path.Base(v.Path))
		for _, candidate := range candidates {
			r := candidate.request
			named := !numbered && r.Media.Kind == "series" && !r.Media.Daily && r.Media.AbsoluteStart == 0 && strings.HasPrefix(root, candidate.title)
			if !named && !strings.HasPrefix(label, candidate.title) && !strings.HasPrefix(folder+" ", candidate.title) && !r.Media.Daily && r.Media.AbsoluteStart == 0 {
				continue
			}
			if ctx.Err() != nil {
				return nil, failure(503, "Transfer inspection timed out.")
			}
			request := candidate.newJob
			var episodes []contract.Episode
			var matched contract.Episode
			var dateIdentity string
			broadcast, dated := delugeAirDate(r.Media, v.Path, relative)
			if dated || named {
				var err error
				if dated {
					r, matched, dateIdentity, err = s.datedDelugeEpisode(ctx, seasons, lineups, st, candidate, broadcast, now)
				} else {
					r, matched, err = s.namedDelugeEpisode(ctx, seasons, st, candidate, v.Path, relative, now)
				}
				if err != nil {
					return nil, err
				}
				if matched.Number == 0 {
					continue
				}
				if request {
					episodes = []contract.Episode{matched}
				}
			} else if request && r.Media.Kind == "series" {
				var err error
				r, episodes, err = s.delugeEpisode(ctx, seasons, st, r, relative, folder, now)
				if err != nil {
					return nil, err
				}
				if len(episodes) == 0 {
					continue
				}
			}
			if !dated && !named && !delugeFileMatch(r, relative, folder) {
				continue
			}
			targets = append(targets, target{r, request, episodes, matched, broadcast.date, dateIdentity})
			total++
			if total > maxRequests {
				return nil, failure(409, "Too many matching files. Check overlapping monitors and requests.")
			}
		}
		if len(targets) != 0 {
			probes = append(probes, inspection{video: v, file: single, relative: relative, targets: targets})
		}
	}

	// Check each eligible file once, using at most the two available
	// ffprobe slots. Preserve torrent order regardless of probe timing.
	var wg sync.WaitGroup
	for worker := 0; worker < min(2, len(probes)); worker++ {
		wg.Go(func() {
			for i := worker; i < len(probes) && ctx.Err() == nil; i += 2 {
				p := &probes[i]
				src, ok := processing.DownloadReceipt(s.roots.downloads, p.relative, p.video.Size)
				if !ok {
					continue
				}
				local, err := src.InspectStreams(ctx, s.roots.downloads)
				if err == nil && validQuality(local.Quality) {
					p.local = local
				}
			}
		})
	}
	wg.Wait()
	for _, p := range probes {
		v, single, local := p.video, p.file, p.local
		if local.File.Path == "" || st.direct != nil && st.sourceAssigned(local.File) {
			if st.automatic {
				return nil, failure(409, "Cannot verify a completed video.")
			}
			continue
		}
		for _, target := range p.targets {
			r, request, episodes := target.r, target.request, target.episodes
			if !matchesRequestQuality(r.RequestQuality, local.Quality) {
				continue
			}
			j := st.Jobs[r.ID]
			if request {
				// Bind review to the current approval or one-time title. A durable job ID is
				// assigned only after the administrator confirms the choice.
				j.Display.ID = r.ID + "/" + r.UpdatedAt
				for _, ep := range episodes {
					j.Display.ID += fmt.Sprintf("/%d/%d/%d/%s/%q", r.Media.SeasonNumber, ep.Number, ep.ProviderID, ep.AirDate, ep.Name)
				}
				j.Display.Revision = 1
			} else if j.Rule.Rank(local.Quality) < 0 {
				continue
			}
			match := prepareDeluge(in, row, single, v, local, r, j, request, st.direct != nil, episodes)
			if target.matched.Number != 0 {
				if st.sourceAssigned(local.File) {
					continue
				}
				if target.airDate != "" {
					match.job.ManualIdentity = target.dateIdentity
					match.option.AirDate = target.airDate
				} else {
					match.job.ManualIdentity = delugeTitleIdentity(r.Media, target.matched)
					match.option.EpisodeTitle = target.matched.Name
				}
				// Bind the browser choice to this provider identity. Keep the original
				// video key for the worker's check against Deluge's full file list.
				match.option.Key = assignmentDigest(match.option.Key, match.job.ManualIdentity)
			}
			out = append(out, match)
			if len(out) > acquisition.MaxDelugeVideos {
				return nil, failure(409, "Too many matching files. Check overlapping monitors and requests.")
			}
		}
	}
	if ctx.Err() != nil {
		return nil, failure(503, "Transfer inspection timed out.")
	}
	return out, nil
}

func prepareDeluge(in contract.DelugeTransfer, row acquisition.DelugeSnapshot, single acquisition.TransferFile, v acquisition.TorrentVideo, local processing.LocalFile, r contract.Request, j fulfillmentJob, request, direct bool, episodes []contract.Episode) delugeMatch {
	lookup := row.Lookup
	j.Selection = &acquisition.MovieSelection{ClientID: in.ClientID, ClientRevision: lookup.ClientRevision, ReleaseID: in.TransferID, Quality: local.Quality}
	j.Hash, j.ClientBinding = lookup.Hash, lookup.ClientBinding
	j.ReleaseTitle, j.ExpectedBytes, j.Usenet = v.Name, v.Size, false
	j.ImportMode, j.AutoCopy, j.NextAttempt = "copy", true, time.Time{}
	j.ReleaseKey, j.SelectedScore, j.PollErrors = "", 0, 0
	source := local.File
	j.ManualSource = &source
	key := torrentVideoKey(j, single, source)
	if row.File.Status == "ambiguous" {
		j.VideoKey = key
	}
	m := r.Media
	title := fmt.Sprintf("%s (%s)", m.Title, m.Year)
	if m.Kind == "series" {
		title += fmt.Sprintf(" S%02dE%02d", m.SeasonNumber, m.EpisodeNumber)
		if m.EpisodeEnd > 0 {
			title += fmt.Sprintf("-E%02d", m.EpisodeEnd)
		}
	}
	option := contract.DelugeImportOption{DelugeTarget: contract.DelugeTarget{ID: r.ID, Revision: j.Display.Revision}, ApprovedRequest: request && !direct, Key: key, Title: title, Name: v.Name, Quality: local.Quality, Size: v.Size}
	if len(episodes) > 0 {
		option.ID = delugeEpisodeToken(r.ID, m)
		for _, ep := range episodes[1:] {
			other := m
			other.EpisodeNumber = ep.Number
			option.AdditionalEpisodes = append(option.AdditionalEpisodes, delugeEpisodeToken(r.ID, other))
		}
		option.RequestedEpisode = !direct
	}
	return delugeMatch{direct: direct, option: option, episodes: episodes, requestID: r.ID, job: j, media: m, file: single, requestStamp: r.UpdatedAt}
}

func (s *Service) reviewDeluge(ctx context.Context, in contract.DelugeReview) (contract.DelugeImportReview, error) {
	out := contract.DelugeImportReview{Options: []contract.DelugeImportOption{}}
	matches, err := s.reviewTransfer(ctx, in.ExistingTransfer, in.Title, &out, nil)
	if err != nil {
		return out, err
	}
	for _, match := range matches {
		out.Options = append(out.Options, match.option)
	}
	return out, nil
}

// A reviewed batch enters the normal durable import queue in one write.
// The import worker rechecks the client, source and ownership before publication.
func (s *Service) queueDeluge(ctx context.Context, in contract.DelugeImportBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if !in.Confirm || len(in.Choices) < 1 || len(in.Choices) > 12 {
		return none, failure(400, "Confirm one to twelve reviewed imports.")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	matches, err := s.reviewTransfer(ctx, in.ExistingTransfer, in.Title, nil, in.Choices)
	if err != nil {
		return none, err
	}
	return s.commitDeluge(ctx, matches, in.Choices)
}

func (s *Service) commitDeluge(ctx context.Context, matches []delugeMatch, choices []contract.DelugeImportChoice) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	selected := map[string]delugeMatch{}
	sources := map[string]bool{}
	inodes := map[[2]uint64]bool{}
	for _, choice := range choices {
		if _, ok := selected[choice.ID]; ok {
			return none, failure(400, "Select one file per monitor or request.")
		}
		for _, match := range matches {
			v := match.option
			if v.ID != choice.ID || v.Revision != choice.Revision || v.Key != choice.Key || match.assignment != choice.Assignment {
				continue
			}
			files := match.job.delugeSources()
			if len(files) == 0 {
				return none, failure(412, "The selected files changed. Refresh the transfer.")
			}
			for _, source := range files {
				inode := [2]uint64{source.Device, source.Inode}
				if sources[source.Path] || source.Inode != 0 && inodes[inode] {
					return none, failure(400, "Select each video only once.")
				}
				sources[source.Path], inodes[inode] = true, true
			}
			if s.monitorAvailability(ctx, match.media, match.job) != "no_match" {
				return none, failure(409, "A library or manager conflicts with this selection. Check ownership before importing.")
			}
			selected[v.ID] = match
			break
		}
		if _, ok := selected[choice.ID]; !ok {
			return none, failure(412, "A monitor, request or video changed. Review the transfer again.")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	if next.Jobs == nil {
		next.Jobs = map[string]fulfillmentJob{}
	}
	next.Monitors = slices.Clone(next.Monitors)
	for id, match := range selected {
		old := next.Jobs[id]
		j := match.job
		if match.followRevision != 0 {
			f := next.DelugeFollows[match.requestID]
			if !match.option.ApprovedRequest || f.Revision != match.followRevision || f.Binding != j.ClientBinding || f.Binding == "" {
				return none, failure(412, "The watch changed during inspection.")
			}
		}
		if (match.followRevision != 0 || j.ManualIdentity != "" || match.direct || len(j.MovieSources) > 0) && slices.ContainsFunc(j.delugeSources(), next.sourceAssigned) {
			return none, failure(412, "This video is already assigned to another import. Refresh the transfer.")
		}
		for _, src := range j.delugeSources() {
			if !src.Matches(s.roots.downloads) {
				return none, failure(412, "A download changed. Review the files again.")
			}
		}
		if match.direct || match.option.ApprovedRequest {
			eligible := match.direct && next.canAddDirectVideo(match.media, time.Now().UTC())
			if !match.direct {
				eligible = slices.ContainsFunc(next.Requests, func(r contract.Request) bool {
					if r.ID != match.requestID || r.UpdatedAt != match.requestStamp || r.Media.Title != match.media.Title || r.Media.Year != match.media.Year || !sameTitle(r.Media, match.media) {
						return false
					}
					if len(match.episodes) > 0 {
						return next.untrackedEpisode(r, match.media) && released(match.media, time.Now().UTC())
					}
					return next.acceptsDelugeRequest(r, time.Now().UTC())
				})
			}
			if !eligible {
				return none, failure(412, "The title, request or download changed. Review the transfer again.")
			}
			fresh, err := newJob(contract.FulfillmentRoute{Kind: match.media.Kind, Revision: 1})
			if err != nil {
				return none, err
			}
			j.Display, j.Route = fresh.Display, fresh.Route
			j.Display.Native = true
			if match.direct || len(match.episodes) > 0 {
				id, err = next.trackDelugeVideo(match, &j)
				if err != nil {
					return none, err
				}
			}
			if len(j.MovieSources) > 0 {
				j.VideoKey = movieSetKey(j, match.file, j.MovieSources, match.option.Parts)
			} else if j.VideoKey != "" {
				j.VideoKey = torrentVideoKey(j, match.file, *j.ManualSource)
			}
		} else if old.Display.Revision != match.option.Revision || old.Display.ID != j.Display.ID || !next.acceptsDeluge(contract.Request{Media: match.media}, old, j.ClientBinding, time.Now().UTC()) {
			return none, failure(412, "The monitor or download changed during approval.")
		}
		message := "Importing the reviewed Deluge video. The original will stay in place."
		if match.followRevision != 0 {
			message = "Importing a matching video from the watched Deluge queue."
		}
		if len(j.MovieSources) > 0 {
			message = fmt.Sprintf("Importing %d movie parts together. All originals stay in Deluge.", len(j.MovieSources))
		}
		updateJob(&j, "waiting", message)
		next.Jobs[id] = j
	}
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	if len(next.Monitors) != len(s.state.Monitors) {
		slices.SortStableFunc(next.Monitors, func(a, b monitorRecord) int { return strings.Compare(a.Media.ReleaseDate, b.Media.ReleaseDate) })
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: len(selected)}, nil
}
