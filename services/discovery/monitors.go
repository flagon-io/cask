package discovery

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/pkg/paging"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type monitorRecord struct {
	RequestID     string                     `json:"request_id,omitempty"`
	StagedFrom    *catalog.WantedIdentity    `json:"staged_from,omitempty"`
	Metadata      *contract.MetadataSchedule `json:"metadata_schedule,omitempty"`
	CalendarCheck time.Time                  `json:"calendar_check,omitzero"`
	Tags          []string                   `json:"tags,omitempty"`
	TagRevision   int                        `json:"tag_revision,omitempty"`
	ID            string                     `json:"id"`
	Media         contract.Media             `json:"media"`
	EpisodeName   string                     `json:"episode_name,omitempty"`
}

func (s *Service) season(ctx context.Context, id, number int) (contract.Season, error) {
	var out contract.Season
	if id < 1 || id > 2147483647 || number < 0 || number > 999 {
		return out, failure(400, "Invalid series or season")
	}
	var raw struct {
		Season   *int `json:"season_number"`
		Episodes []struct {
			ID      int    `json:"id"`
			Number  int    `json:"episode_number"`
			Season  *int   `json:"season_number"`
			Name    string `json:"name"`
			Runtime int    `json:"runtime"`
			AirDate string `json:"air_date"`
		} `json:"episodes"`
	}
	target := s.provider.base.JoinPath("tv", strconv.Itoa(id), "season", strconv.Itoa(number))
	if err := s.provider.get(ctx, s.token(), target, &raw); err != nil {
		return out, err
	}
	if raw.Season == nil || *raw.Season != number || raw.Episodes == nil || len(raw.Episodes) > 2000 {
		return out, failure(503, "Invalid season response")
	}
	out.Number = number
	out.Episodes = []contract.Episode{}
	seen := map[int]bool{}
	for _, ep := range raw.Episodes {
		if ep.Season == nil || *ep.Season != number || ep.Number < 1 || ep.Number > 9999 || seen[ep.Number] {
			return contract.Season{}, failure(503, "Invalid episode identity")
		}
		seen[ep.Number] = true
		if _, err := time.Parse(time.DateOnly, ep.AirDate); err != nil {
			ep.AirDate = ""
		}
		if ep.Runtime < 0 || ep.Runtime >= 10000 {
			ep.Runtime = 0
		}
		out.Episodes = append(out.Episodes, contract.Episode{ProviderID: ep.ID, RuntimeMinutes: ep.Runtime, Number: ep.Number, Name: shorten(ep.Name, 160), AirDate: ep.AirDate})
	}
	return out, nil
}

// Both approval jobs and direct monitors share one durable scheduler.
// Monitors never enter the household request history or emit fake approvals.
func (st state) work() iter.Seq[contract.Request] {
	return func(yield func(contract.Request) bool) {
		for _, r := range st.Requests {
			if !yield(r) {
				return
			}
		}
		for _, m := range st.Monitors {
			if !yield(contract.Request{ID: m.ID, Media: m.Media, Status: "approved"}) {
				return
			}
		}
	}
}
func sameTitle(a, b contract.Media) bool   { return a.Kind == b.Kind && a.TMDBID == b.TMDBID }
func overlappingEditions(a, b string) bool { return a == "" || b == "" || a == b }

func overlapsTitle(a, b contract.Media) bool {
	return sameTitle(a, b) && overlappingEditions(a.MovieEdition, b.MovieEdition)
}

func monitorsTitle(st state, m contract.Media) bool {
	return slices.ContainsFunc(st.Following, func(f seasonFollow) bool { return sameTitle(f.Series, m) }) || slices.ContainsFunc(st.Monitors, func(v monitorRecord) bool { return overlapsTitle(v.Media, m) })
}
func (s *Service) monitors(offset, limit int, filter monitorFilter) contract.Monitors {
	return s.monitorWindow(offset, limit, filter, nil)
}
func (s *Service) monitorWindow(offset, limit int, filter monitorFilter, pager *paging.Pager) contract.Monitors {
	search := parseMonitorSearch(filter.query)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.Monitors{FileChecks: s.fileChecksLocked(), MonitorCount: len(s.state.Monitors), Items: []contract.Monitor{}}
	for key, scope := range s.state.activeFeeds(time.Now()) {
		if f, ok := s.state.Feeds[key]; ok {
			f.Status.SourceBinding = scope.source
			for id, status := range s.ircChannels {
				f.Status.Channels = append(f.Status.Channels, contract.AnnouncementChannel{ID: id, Status: status})
			}
			slices.SortFunc(f.Status.Channels, func(a, b contract.AnnouncementChannel) int { return strings.Compare(a.ID, b.ID) })
			out.Feeds = append(out.Feeds, f.Status)
		}
	}
	slices.SortFunc(out.Feeds, func(a, b contract.FeedStatus) int { return strings.Compare(a.Source+"|"+a.Kind, b.Source+"|"+b.Kind) })
	now := time.Now().UTC()
	today := now.Format(time.DateOnly)
	tags := s.state.wantedTags()
	for _, f := range s.state.MovieFollowing {
		row := f.display()
		_, row.FutureRoute = s.state.futurePolicy(f.RouteTag, moviePolicy(f.Selection), tags)
		out.MovieFollowing = append(out.MovieFollowing, row)
	}
	for _, f := range s.state.Following {
		_, route := s.state.futurePolicy(f.RouteTag, f.monitorPolicy, tags)
		out.Following = append(out.Following, contract.SeasonFollow{UpgradeGroup: upgradeGroup(&f.Rule), Sonarr: f.Sonarr, FromManager: f.StagedFrom != nil, FromApproval: f.RequestID != "", AutoExtension: f.AutoExtension, UseLinkedSeries: f.Series.UseLinkedSeries, FutureRoute: route, StartAt: f.StartAt, Paused: f.Paused, FromSeason: f.FromSeason, FilenameTemplate: f.Series.FilenameTemplate, IndividualPositions: len(f.AbsolutePositions) > 0, AbsoluteGroup: f.Series.AbsoluteGroup, AbsoluteStart: f.Series.AbsoluteStart, Daily: f.Series.Daily, SearchTitle: f.Series.SearchTitle, AirTime: f.Series.AirTime, TVMazeID: f.Series.TVMazeID, AllowDateOnly: f.Series.AllowDateOnly, AlternateClient: f.Rule.AlternateClient, AdditionalSources: f.Rule.AdditionalSources, SourceBinding: f.Rule.SourceBinding, ClientBinding: f.Rule.ClientBinding, PreferPacks: f.PreferPacks, FollowSeries: f.All, Upgrade: f.Upgrade, UpgradeScore: f.UpgradeScore, AutoReplace: f.AutoReplace, Remaining: len(f.Pending), KnownCount: f.count(), ID: f.ID, Revision: f.Revision, Title: f.Series.Title, Season: f.Series.SeasonNumber, Quality: f.Rule.Quality, NextCheck: f.Next.UTC().Format(time.RFC3339), Problem: f.Problem})
	}
	var indices []int
	for idx, m := range s.state.Monitors {
		if !m.hasTag(filter.tag) || filter.status == "manager_paused" && m.StagedFrom == nil {
			continue
		}
		j := s.state.Jobs[m.ID]
		status := j.monitorState(m.Media, now)
		if filter.kind != "" && m.Media.Kind != filter.kind || !filter.matchesStatus(status, j) {
			continue
		}
		if !search.matches(m, qualityOrder(j.Rule)) {
			continue
		}
		indices = append(indices, idx)
	}
	out.Tags = slices.Sorted(maps.Keys(tags))
	out.Total = len(indices)
	key := func(idx int) paging.Key {
		m := s.state.Monitors[idx]
		return paging.Key{Name: fmt.Sprintf("%s|%s|%010d|%010d", m.Media.ReleaseDate, m.Media.Title, m.Media.SeasonNumber, m.Media.EpisodeNumber), ID: m.ID}
	}
	slices.SortFunc(indices, func(a, b int) int { return key(a).Compare(key(b)) })
	start, end := pager.Window(out.Total, offset, limit, false, func(i int) paging.Key { return key(indices[i]) })
	for _, idx := range indices[start:end] {
		m := s.state.Monitors[idx]
		j := s.state.Jobs[m.ID]
		state := s.withFulfillmentLocked(contract.Request{ID: m.ID})
		state.Fulfillment.TransferID = j.transferID()
		if j.MovieSet != nil {
			state.Fulfillment.Inspections = j.fileInspections()
		}
		row := contract.Monitor{ReplaceStall: j.ReplaceStall, CanArmStall: j.canArmStall(), KeepBackups: j.KeepBackups, CanSetExtensionPolicy: j.canSetExtensionPolicy(), AutoExtension: j.AutoExtension, CanRebind: j.canRebind(), AutoReplace: j.AutoReplace, Stalled: j.stalled(), CanReplace: j.canReplace(), BlockedReleases: len(j.Excluded), Upgrade: j.Upgrade, UpgradeScore: j.UpgradeScore, SeasonPack: j.PackGroup != "", ID: m.ID, Media: m.Media, EpisodeName: m.EpisodeName, Quality: j.Rule.Quality, Rule: j.Rule, Fulfillment: *state.Fulfillment}
		if filter.status == "skipped" {
			row.Skipped = j.skips()
			row.CanAllow = j.canAllowRelease()
		}
		if m.Media.AirTime != nil || m.Media.TVMazeID > 0 {
			if at := releaseInstant(m.Media); !at.IsZero() {
				if m.Media.TVMazeID > 0 && m.Media.BroadcastAt == "" {
					row.SearchAfter = at.Format(time.RFC3339)
				} else {
					row.AirsAt = at.Format(time.RFC3339)
				}
			}
		}
		row.FromManager = m.StagedFrom != nil
		row.Tags, row.TagRevision = m.Tags, m.TagRevision
		row.CanReschedule = j.canReschedule(m.Media)
		if row.CanReschedule {
			row.Metadata = m.Metadata
		}
		row.CanTryPack = j.canTryPack(m.Media, today)
		row.CanSplitPack = s.state.canSplitPack(j)
		if j.PackGroup != "" {
			row.AutoReplace = j.AutoReplace && j.PackRetries < automaticLimit
			if j.packStallEligible() && !j.ReplaceStall && j.Watch != nil {
				_, err := s.state.reviewPackStall(m.ID, false)
				row.CanArmPackStall = err == nil
			}
		}
		if j.PackGroup != "" && j.Display.Status == "import_failed" {
			_, err := s.state.reviewPack(m.ID)
			row.CanReplacePack = err == nil
			if reason, ok := err.(serviceError); ok {
				row.PackReplacementHold = reason.message
			}
		}
		row.PackRequired = s.state.packRemovalBlocked(m.ID, j)
		row.ExtensionChange = j.extensionChange()
		row.ImportOnly = j.importOnly()
		row.CanAdopt = s.state.canAdopt(j) && s.roots.library != ""
		row.CanSwitch = j.canSwitch()
		row.BackupCount = len(j.Versions)
		row.CanReacquire = j.canReacquire()
		row.CanReacquireEpisode = s.state.canReacquireEpisode(j)
		row.Reacquiring = j.ReacquireFolder != 0
		row.Staging = j.StageID != ""
		row.Switching = j.SwitchID != "" || row.Staging
		row.Adopted = j.Adopted
		row.RecoveryOnly = j.recoveryOnly()
		row.FileState = j.fileHealth()
		if j.checkableFile() {
			row.CanInspect = s.roots.library != "" && j.Published.Library.Inode != 0
			row.StreamState = j.Published.StreamState
			if j.Published.Review != (contract.CodecReview{}) {
				row.Review = &j.Published.Review
			}
			row.StreamsChecked = j.Published.StreamsChecked
			row.CanRestore = j.canRestore()
			row.CanReviewFolder = j.reviewableFolder(m.Media)
		}
		if j.Installed != nil && j.ReacquireFolder == 0 {
			row.InstalledQuality = j.Installed.Quality
			row.InstalledTier = j.Installed.Tier
			row.InstalledScore = j.Installed.Score
		}
		out.Items = append(out.Items, row)
	}
	return out
}
func (s *Service) checkMonitorRule(ctx context.Context, rule acquisition.MovieRule) error {
	return s.checkMonitorEndpoints(ctx, rule, false)
}

func (s *Service) checkMonitorEndpoints(ctx context.Context, rule acquisition.MovieRule, requireDeluge bool) error {
	if !validRule(&rule) {
		return failure(400, "Select a source, client and valid quality limits")
	}
	settings := s.movieSettings(ctx)
	if !settings.EndpointsAvailable {
		return failure(503, "Could not verify transfer settings")
	}
	if !compatibleEndpoints(settings.Endpoints, &rule) {
		return failure(409, "Source or client changed. Refresh your settings.")
	}
	if requireDeluge && (rule.AlternateClient != nil || !slices.ContainsFunc(settings.Endpoints.DelugeQueues, func(q acquisition.MovieEndpoint) bool {
		return q.Binding == rule.ClientBinding
	})) {
		return failure(409, "Choose a writable Deluge client for library recovery.")
	}
	if rule.CopyToLibrary && !settings.CanImport {
		return failure(409, "Configure the download and library folders before enabling imports")
	}
	return nil
}

// Editing never changes title identity, follows, active transfers or other episodes.
// Recheck the revision under lock after fetching connection bindings over HTTP.
func (s *Service) editMonitor(ctx context.Context, id string, in contract.MonitorRuleWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if err := s.checkMonitorRule(ctx, in.Rule); err != nil {
		return none, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.state.Monitors, func(m monitorRecord) bool { return m.ID == id })
	if i < 0 {
		return none, failure(404, "Monitor not found")
	}
	j := s.state.Jobs[id]
	if j.Display.Revision != in.Revision {
		return none, failure(412, "Monitor changed. Reopen it to review the latest settings.")
	}
	m := s.state.Monitors[i].Media
	changeDateMode := in.Daily != nil && *in.Daily != m.Daily
	if changeDateMode {
		if m.Kind != "series" || m.SeasonNumber < 1 || m.EpisodeEnd != 0 {
			return none, failure(400, "Choose a single regular episode for air-date matching")
		}
		m.DailyMapping = nil
		m.Daily = *in.Daily
		m.DailyPart = 0
		m.DailyTitle, m.DailyEpisodeID = "", 0
	}
	renumber := in.AbsoluteStart != nil && *in.AbsoluteStart != m.AbsoluteStart
	if renumber && m.AbsoluteGroup != "" {
		return none, failure(409, "This episode uses a reviewed TMDB order. Stop monitoring it before changing numbering.")
	}
	if renumber {
		m.AbsoluteStart = *in.AbsoluteStart
	}
	if !validAbsolute(m) {
		return none, failure(400, "Check the absolute numbering for this episode")
	}
	rename := in.SearchTitle != nil && *in.SearchTitle != m.SearchTitle
	if rename {
		if !validSearchTitle(m.Kind, *in.SearchTitle) {
			return none, failure(400, "Enter a valid series search title")
		}
		m.SearchTitle = *in.SearchTitle
	}
	changed, err := updateSearchRule(&j, m, in.Rule, time.Now().UTC(), rename || changeDateMode || renumber)
	if err != nil || !changed {
		return none, err
	}
	next := s.state
	if rename || changeDateMode || renumber {
		next.Monitors = slices.Clone(next.Monitors)
		next.Monitors[i].Media = m
	}
	putJob(&next, id, j)
	return contract.MonitorResult{Count: 1}, s.commit(next)
}

func updateSearchRule(j *fulfillmentJob, media contract.Media, rule acquisition.MovieRule, now time.Time, matchingChanged bool) (bool, error) {
	if !slices.Contains([]string{"monitoring", "cancelled", "blocked"}, j.Display.Status) {
		return false, failure(409, "Pause queued searches before editing. Transfers cannot be changed.")
	}
	if j.ReacquireFolder != 0 {
		return false, failure(409, "The approved replacement search must keep its reviewed settings.")
	}
	if rule.RequiredAudioLanguages != "" && !rule.CopyToLibrary {
		return false, failure(409, "Audio language checks require library imports on every selected monitor.")
	}
	if j.Upgrade {
		return false, failure(409, "Upgrade rules stay fixed for the lifetime of this monitor")
	}
	if j.PackGroup != "" {
		return false, failure(409, "Remove and recreate the pack monitors to change their rule")
	}
	if !matchingChanged && sameRule(j.Rule, &rule) {
		return false, nil
	}
	if !rule.CopyToLibrary {
		j.AutoReplace = false
	}
	j.PackTrial, j.PackTrialSize = "", 0
	j.ReleaseKey = ""
	j.Rule = &rule
	j.FeedMirrors = nil
	j.FirstFallback = time.Time{}
	j.Selection = nil
	j.Searches = 0
	j.SearchFailures = 0
	j.NextAttempt = time.Time{}
	switch j.Display.Status {
	case "monitoring":
		schedule(j, media, now)
	case "cancelled":
		updateJob(j, "cancelled", "Settings saved. Monitoring is paused.")
	case "blocked":
		updateJob(j, "blocked", "Settings saved. Retry when ready.")
	}
	return true, nil
}

func (s *Service) monitorTargets(ctx context.Context, in contract.MonitorInput) ([]monitorRecord, error) {
	return s.resolveMonitorTargets(ctx, in, nil, nil)
}

// A Sonarr handoff checks the rule and loads the series once for all seasons.
// Every season then uses the same numbered-episode checks as a manual monitor.
func (s *Service) resolveMonitorTargets(ctx context.Context, in contract.MonitorInput, batch *sonarrBatch, preview *contract.Season) ([]monitorRecord, error) {
	if in.DailyMapping != nil && (!in.Daily || in.Combined || in.FollowSeries || in.FollowSeason || len(in.Episodes) == 0) {
		return nil, failure(400, "Assign parts only to individual daily episodes on one date.")
	}
	if !validExtraSeasons(in) {
		return nil, failure(400, "Enable imports and choose up to ten seasons in ascending order with at most 250 selected episodes.")
	}
	if in.FutureRoute != nil && !in.FollowSeries && !in.FollowSeason {
		return nil, failure(400, "Enable an episode subscription before choosing a future route")
	}
	if !validStart(in.FollowSeries, in.StartAt, in.FromSeason) {
		return nil, failure(400, "Choose a regular starting episode for a series subscription")
	}
	if in.UseLinkedSeries && (in.Kind != "series" || !in.Rule.CopyToLibrary || strings.Contains(in.FilenameTemplate, "{id}")) {
		return nil, failure(400, "Linked folders require series imports and filenames without TMDB tags.")
	}
	if in.FilenameTemplate != "" && (!in.Rule.CopyToLibrary || !processing.ValidTemplate(in.FilenameTemplate, in.Kind == "series")) {
		return nil, failure(400, "Enable imports and enter a valid filename template")
	}
	if in.AbsolutePackStart != 0 && in.AbsolutePackEnd == 0 || (in.AbsolutePackEnd != 0) != (in.SeasonPack && in.AbsoluteStart > 0) {
		return nil, failure(400, "Confirm the last absolute release number for a season batch")
	}
	if len(in.AbsolutePositions) > 0 && (in.AbsoluteGroup == "" || len(in.AbsolutePositions) > 2000) {
		return nil, failure(400, "Choose a reviewed TMDB episode map.")
	}
	if in.AbsoluteGroup != "" && (!orderKey.MatchString(in.AbsoluteGroup) || in.AbsoluteStart == 0) {
		return nil, failure(400, "Choose a valid TMDB absolute order and first number")
	}
	if in.AbsoluteStart != 0 && (in.AbsoluteStart < 1 || in.AbsoluteStart > 9999 || in.Kind != "series" || in.Season < 1 || in.Daily || in.Combined || in.Specials || in.FollowSeries || in.PreferPacks) {
		return nil, failure(400, "Use absolute numbering for one regular season without daily or combined releases")
	}
	if in.Daily && (in.Kind != "series" || in.Specials || in.SeasonPack || in.PreferPacks) {
		return nil, failure(400, "Use air-date matching for regular episodes without season packs")
	}
	if !validSearchTitle(in.Kind, in.SearchTitle) {
		return nil, failure(400, "Enter a valid series search title")
	}
	if in.AllowDateOnly && !in.AutomaticAirTime {
		return nil, failure(400, "Date-only scheduling requires TVmaze")
	}
	if in.AutomaticAirTime && (in.Kind != "series" || in.AirTime != nil || in.Specials || in.Combined || in.SeasonPack || in.PreferPacks) {
		return nil, failure(400, "Use automatic TVmaze scheduling for individual regular episodes or subscriptions without a manual clock.")
	}
	if !validAirTime(in.Kind, in.AirTime) || in.AirTime != nil && (in.Combined || in.SeasonPack || in.PreferPacks) {
		return nil, failure(400, "Select a valid time and time zone for individual episodes without season packs")
	}
	if !medianame.ValidEdition(in.Kind, in.MovieEdition) {
		return nil, failure(400, "Choose a supported edition for a movie")
	}
	if !validWindow(in.Kind, in.MovieWindow) {
		return nil, failure(400, "Select a valid movie release window")
	}
	if in.PreferPacks && (!(in.FollowSeason || in.FollowSeries) || !policyFor(in).valid()) {
		return nil, failure(400, "Pack preference requires a subscription with library imports.")
	}
	if in.Combined && (in.Kind != "series" || in.Season < 1 || in.FollowSeason || in.FollowSeries || in.SeasonPack || in.Specials || len(in.Episodes) < 2 || len(in.Episodes) > 8) {
		return nil, failure(400, "Select two to eight consecutive aired episodes from one regular season")
	}
	if in.Specials && (in.Kind != "series" || in.Season != 0 || in.FollowSeries || in.FollowSeason || in.SeasonPack) {
		return nil, failure(400, "Select specials individually without following a season or requesting a pack")
	}
	if in.AutoReplace && !in.Rule.CopyToLibrary {
		return nil, failure(400, "Automatic replacement requires imports")
	}
	if in.FollowSeries && (in.Kind != "series" || in.FollowSeason || in.SeasonPack || in.Season != 0 || len(in.Episodes) != 0) {
		return nil, failure(400, "Select an entire series without individual episode options")
	}
	if in.Upgrade && !validUpgrade(&in.Rule, in.UpgradeScore) || !in.Upgrade && (in.UpgradeScore != 0 || in.AutoExtension) {
		return nil, failure(400, "Enable imports and choose a fallback or an attainable score target for upgrades")
	}
	if in.SeasonPack && (in.Kind != "series" || in.FollowSeason || len(in.Episodes) < 1) {
		return nil, failure(400, "Choose episodes from one fully aired season without following new episodes")
	}
	if !validKind(in.Kind) || in.TMDBID <= 0 || in.TMDBID > 2147483647 {
		return nil, failure(400, "Select a title, source, client and valid quality limits")
	}
	if in.Kind == "series" && !in.FollowSeries && (in.Season < 0 || in.Season == 0 && !in.Specials || in.Season > 999 || len(in.Episodes) < 1 || len(in.Episodes) > 250) || in.Kind == "movie" && (in.FollowSeason || in.Season != 0 || len(in.Episodes) != 0) {
		return nil, failure(400, "Select one movie or up to 250 episodes")
	}
	if err := s.checkMonitorRule(ctx, in.Rule); err != nil {
		return nil, err
	}
	media, err := s.provider.monitorDetail(ctx, s.token(), in.Kind, in.TMDBID, in.MovieWindow)
	if err != nil {
		return nil, err
	}
	if start := in.StartAt; start != nil {
		if !slices.Contains(media.SeasonNumbers, start.Season) {
			return nil, failure(409, "Starting season is no longer listed. Refresh the series.")
		}
		season, err := s.season(ctx, in.TMDBID, start.Season)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(season.Episodes, func(ep contract.Episode) bool { return ep.Number == start.Episode }) {
			return nil, failure(409, "Starting episode is no longer listed. Refresh the season.")
		}
	}
	if in.Specials && !media.HasSpecials {
		return nil, failure(409, "Specials are no longer listed. Refresh the series.")
	}
	if !movieYear.MatchString(media.Year) && !in.FollowSeries {
		return nil, failure(409, "A premiere year is required for matching releases")
	}
	media.MovieEdition = in.MovieEdition
	media.UseLinkedSeries = in.UseLinkedSeries
	if media.UseLinkedSeries {
		if !movieYear.MatchString(media.Year) || strings.Contains(strings.ToLower(media.Title), "{tmdb-") || s.monitorAvailability(ctx, media, fulfillmentJob{}) != "on_server" {
			return nil, failure(409, "Cannot verify a unique linked series folder. Match the exact title and year in Library before continuing.")
		}
	}
	media.FilenameTemplate = in.FilenameTemplate
	if in.FilenameTemplate != "" || in.Kind == "series" && in.Rule.CopyToLibrary {
		check := processing.Movie{LinkedSeries: in.UseLinkedSeries, MovieEdition: in.MovieEdition, FilenameTemplate: in.FilenameTemplate, Title: media.Title, Year: "2000", TMDBID: media.TMDBID}
		if in.Kind == "series" {
			check.Season, check.Episode = 1, 1
		}
		if _, _, err := check.PreviewName(); err != nil {
			return nil, failure(400, "Check the title and filename template before monitoring. Episode files must identify one episode or range.")
		}
	}
	media.AbsoluteGroup = in.AbsoluteGroup
	media.AbsoluteStart = in.AbsoluteStart
	media.Daily = in.Daily
	media.SearchTitle = in.SearchTitle
	media.AirTime = in.AirTime
	var broadcasts mazeShow
	if in.AutomaticAirTime {
		broadcasts, err = s.mazeSchedule(ctx, media)
		if err != nil {
			return nil, err
		}
		media.TVMazeID = broadcasts.ID
		media.AllowDateOnly = in.AllowDateOnly
	}
	media.Overview = ""
	media.Genres = nil
	media.BackdropURL = ""
	if batch != nil {
		return s.sonarrTargets(ctx, in, media, batch)
	}
	if !in.FollowSeries {
		media.SeasonNumbers = nil
	}
	if in.Kind == "movie" || in.FollowSeries {
		return []monitorRecord{{Media: media}}, nil
	}
	season, err := s.season(ctx, in.TMDBID, in.Season)
	if err != nil {
		return nil, err
	}
	if preview != nil && in.SeasonPack && len(in.AdditionalSeasons) == 0 {
		*preview = season
	}
	return s.monitorSeasonTargets(ctx, in, media, broadcasts, season)
}

func (s *Service) monitorSeasonTargets(ctx context.Context, in contract.MonitorInput, media contract.Media, broadcasts mazeShow, season contract.Season) ([]monitorRecord, error) {
	if len(in.AdditionalSeasons) > 0 {
		return s.multiTargets(ctx, in, media, season)
	}
	if in.SeasonPack && in.AbsoluteStart > 0 {
		media.AbsolutePackStart = in.AbsolutePackStart
		media.AbsolutePackEnd = in.AbsolutePackEnd
		if len(in.AbsolutePositions) > 0 {
			if first := firstSeasonEpisode(season); first > 1 {
				media.BatchFirstEpisode = first
			}
			media.BatchEpisodes = batchEpisodes(media, in.AbsolutePositions)
			if len(media.BatchEpisodes) == 0 || !in.Rule.CopyToLibrary {
				return nil, failure(409, "Enable imports and choose a TMDB range of up to 250 releases with regular episodes at both ends.")
			}
		}
	}
	positions, err := s.verifySeasonOrder(ctx, media, season, in.AbsolutePositions, false)
	if err != nil {
		return nil, err
	}
	if in.SeasonPack {
		if in.AbsoluteStart > 0 {
			if !matchesAbsoluteSeason(media, season) {
				return nil, failure(409, "Choose 2–250 consecutive episodes in this season, ending by release 9999")
			}
		}
		size := len(season.Episodes)
		if media.AbsolutePackStart > 0 {
			size = media.AbsolutePackEnd - media.AbsolutePackStart + 1
		}
		if size < 2 || len(in.Episodes) != size && !in.Rule.CopyToLibrary {
			return nil, failure(409, "Enable library imports to select part of a season pack")
		}
		for _, ep := range season.Episodes {
			if !packIncludes(media, ep.Number) {
				continue
			}
			if ep.AirDate == "" || ep.AirDate > time.Now().UTC().Format(time.DateOnly) {
				return nil, failure(409, "Every episode in the requested pack must have aired")
			}
		}
	}
	if in.FollowSeason && len(season.Episodes) != len(in.Episodes) {
		return nil, failure(409, "Select all announced episodes to follow this season. Refresh if the season has changed.")
	}
	records := []monitorRecord{}
	first := firstSeasonEpisode(season)
	for _, ep := range season.Episodes {
		if !slices.Contains(in.Episodes, ep.Number) {
			continue
		}
		m := media
		m.SeasonNumber = in.Season
		m.EpisodeNumber = ep.Number
		if m.AbsoluteGroup != "" {
			m.AbsoluteEpisodeID = ep.ProviderID
			if len(positions) > 0 {
				m.AbsolutePosition = positions[ep.Number-first]
			}
		}
		if !validAbsolute(m) {
			return nil, failure(400, "Selected episodes must fit the batch and their absolute numbers cannot exceed 9999")
		}
		m.ReleaseDate = ep.AirDate
		broadcasts.assign(&m, ep.Name, season)
		if in.DailyMapping != nil {
			m.DailyMapping = in.DailyMapping
			m.DailyPart = 1 + slices.Index(in.DailyMapping.Order, ep.Number)
			if !matchesDailyMapping(season, m) {
				return nil, failure(409, "Review the current broadcasts and assign every part exactly once.")
			}
		} else if !in.Combined && !setDailyPart(season, &m) {
			return nil, failure(409, "Cannot verify the identity of every same-day broadcast. Review the season before using numbered releases.")
		}
		records = append(records, monitorRecord{Media: m, EpisodeName: ep.Name})
	}
	if len(records) != len(in.Episodes) {
		return nil, failure(409, "Season changed or selection includes duplicate episodes. Refresh the season.")
	}
	if in.Combined {
		slices.SortFunc(records, func(a, b monitorRecord) int { return a.Media.EpisodeNumber - b.Media.EpisodeNumber })
		first := records[0]
		for i, record := range records {
			if record.Media.EpisodeNumber != first.Media.EpisodeNumber+i || record.Media.ReleaseDate == "" || record.Media.ReleaseDate > time.Now().UTC().Format(time.DateOnly) {
				return nil, failure(409, "Every episode in a combined release must be consecutive and aired")
			}
			first.Media.ReleaseDate = max(first.Media.ReleaseDate, record.Media.ReleaseDate)
		}
		first.Media.EpisodeEnd = records[len(records)-1].Media.EpisodeNumber
		if !setDailyPart(season, &first.Media) {
			return nil, failure(409, "Every episode in a combined daily file must share one air date")
		}
		first.EpisodeName = fmt.Sprintf("%d episodes in one file", len(records))
		return []monitorRecord{first}, nil
	}
	return records, nil
}

// Preview reads one canonical movie or episode and cannot create a job, follow or transfer.
func (s *Service) previewMonitor(ctx context.Context, in contract.MonitorInput) (contract.MoviePreview, error) {
	if in.FollowSeries || in.FollowSeason || in.Kind == "series" && !in.SeasonPack && !in.Combined && len(in.Episodes) != 1 {
		return contract.MoviePreview{}, failure(400, "Preview one movie or episode at a time")
	}
	var season contract.Season
	targets, err := s.resolveMonitorTargets(ctx, in, nil, &season)
	if err != nil {
		return contract.MoviePreview{}, err
	}
	m := targets[0].Media
	if m.TVMazeID > 0 && releaseInstant(m).IsZero() {
		return contract.MoviePreview{}, mazeConflict()
	}
	if !released(m, time.Now()) {
		return contract.MoviePreview{}, failure(409, "Search is available after the confirmed release date")
	}
	preview, _, err := s.matchRule(ctx, contract.Request{ID: "preview", Media: m}, &in.Rule, in.SeasonPack, season.Episodes, 0)
	return preview, err
}

func schedule(j *fulfillmentJob, m contract.Media, now time.Time) {
	j.NextAttempt = time.Time{}
	updateJob(j, "monitoring", "Checking the library before searching")
	if !released(m, now) {
		updateJob(j, "monitoring", "Waiting for a confirmed release date")
		if date := releaseInstant(m); !date.IsZero() {
			j.NextAttempt = date
			if m.Kind == "movie" {
				j.NextAttempt = movieDateCheck(now, date)
			}
			j.Display.Message = "Scheduled for " + m.ReleaseDate
			if m.TVMazeID > 0 {
				j.NextAttempt = now.Add(broadcastDelay(now, date))
				j.Display.Message = broadcastMessage(m)
			}
		}
	}
}
func (s *Service) addMonitors(ctx context.Context, in contract.MonitorInput) (contract.MonitorResult, error) {
	return s.addMonitorsAs(ctx, in, actor{})
}

func (s *Service) addMonitorsAs(ctx context.Context, in contract.MonitorInput, a actor) (contract.MonitorResult, error) {
	if in.StartPaused && (in.FollowSeries || in.FollowSeason || in.SeasonPack || len(in.AdditionalSeasons) > 0 || in.ApproveRequestID != "" || !in.Rule.CopyToLibrary) {
		return contract.MonitorResult{}, failure(400, "Start paused requires individual monitors with library imports.")
	}
	if in.ApproveRequestID != "" && !a.admin {
		return contract.MonitorResult{}, failure(403, "Administrator access required")
	}
	var result contract.MonitorResult
	targets, err := s.monitorTargets(ctx, in)
	if err != nil {
		return result, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if getRoute(s.state, in.Kind).Enabled {
		return result, failure(409, "Disable delegation for this media type first")
	}
	next := s.state
	approving := false
	if in.ApproveRequestID != "" {
		if in.Kind != "series" || len(in.AdditionalSeasons) > 0 {
			return result, failure(400, "Select the requested series or season")
		}
		i := slices.IndexFunc(next.Requests, func(r contract.Request) bool { return r.ID == in.ApproveRequestID })
		if i < 0 {
			return result, failure(404, "Request not found")
		}
		r := next.Requests[i]
		if !sameRule(&in.Rule, requestRule(&in.Rule, r.RequestQuality)) {
			return result, qualityConflict()
		}
		matchesScope := r.Season == nil && in.FollowSeries || r.Season != nil && !in.FollowSeries && *r.Season == in.Season
		if !matchesScope || !sameTitle(r.Media, targets[0].Media) || (r.Status != "pending" && r.Status != "approved") || next.blocks(r.Media) {
			return result, failure(409, "Review the current request before monitoring")
		}
		if r.Status == "pending" {
			next.Requests = slices.Clone(next.Requests)
			if _, err := stageDecision(&next, i, "approved", a, true); err != nil {
				return result, err
			}
			approving = true
		}
	}
	for _, r := range next.Requests {
		if sameTitle(r.Media, targets[0].Media) && (r.Status == "approved" || r.Status == "pending") {
			if r.Season != nil && !in.FollowSeries && !packContainsSeason(targets[0].Media, *r.Season) {
				continue
			}
			if r.RequestQuality != "" && !sameRule(&in.Rule, requestRule(&in.Rule, r.RequestQuality)) {
				return result, qualityConflict()
			}
			if r.Status == "pending" || s.state.Jobs[r.ID].Display.ID != "" {
				return result, failure(409, "Review the active request or fulfillment job first")
			}
		}
	}
	if len(in.AdditionalSeasons) > 0 {
		return s.addMultiLocked(in, targets)
	}
	// A combined file is a single monitor. Never add it over an existing
	// episode or let a partial pack take over any part of a range.
	if in.Combined || in.SeasonPack {
		for _, m := range s.state.Monitors {
			if in.SeasonPack && m.Media.PackSpan != nil && sameTitle(m.Media, targets[0].Media) && packContainsSeason(m.Media, in.Season) {
				return result, failure(409, "An existing multi-season pack covers this season. Review Wanted first.")
			}
			if !sameTitle(m.Media, targets[0].Media) || m.Media.SeasonNumber != in.Season {
				continue
			}
			if in.SeasonPack && m.Media.EpisodeEnd == 0 {
				if (in.AbsolutePackStart != 0 || m.Media.AbsolutePackStart != 0) && slices.Contains(in.Episodes, m.Media.EpisodeNumber) && !sameBatch(m.Media, targets[0].Media) {
					return result, failure(409, "An episode is already monitored with different batch settings. Review Wanted first.")
				}
				// Existing pack validation below handles single episodes
				// and preserves idempotent repeats of the same selection.
				continue
			}
			if in.Combined && targets[0].Media.EpisodeNumber == m.Media.EpisodeNumber && targets[0].Media.EpisodeEnd == m.Media.EpisodeEnd {
				continue
			}
			if slices.ContainsFunc(in.Episodes, func(n int) bool { return covers(m.Media, n) }) {
				return result, failure(409, "An episode is already monitored. Review Wanted before combining releases.")
			}
		}
	}
	if in.FollowSeries {
		if err := followSeason(&next, targets[0].Media, in); err != nil {
			return result, err
		}
		if len(next.Following) == len(s.state.Following) {
			if approving {
				return result, s.commit(next)
			}
			return result, nil
		}
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	if in.DailyMapping != nil {
		for _, old := range next.Monitors {
			m := old.Media
			if !sameTitle(m, targets[0].Media) || m.SeasonNumber != in.Season {
				continue
			}
			if m.Daily && m.ReleaseDate == targets[0].Media.ReleaseDate || slices.ContainsFunc(in.Episodes, func(n int) bool { return covers(m, n) }) {
				if m.DailyMapping == nil || m.DailyMapping.Review != in.DailyMapping.Review || !slices.Equal(m.DailyMapping.Order, in.DailyMapping.Order) {
					return result, failure(409, "An existing monitor uses a different episode mapping. Review Wanted first.")
				}
			}
		}
	}
	if in.AbsoluteGroup != "" {
		for _, old := range next.Monitors {
			if !sameTitle(old.Media, targets[0].Media) || old.Media.SeasonNumber != in.Season {
				continue
			}
			for _, target := range targets {
				if covers(old.Media, target.Media.EpisodeNumber) && (old.Media.AbsoluteGroup != in.AbsoluteGroup || old.Media.AbsoluteStart != in.AbsoluteStart || old.Media.AbsoluteEpisodeID != target.Media.AbsoluteEpisodeID || old.Media.AbsolutePosition != target.Media.AbsolutePosition) {
					return result, failure(409, "A selected episode already uses different numbering. Review Wanted first.")
				}
			}
		}
	}
	if in.FollowSeason {
		if err := followSeason(&next, targets[0].Media, in); err != nil {
			return result, err
		}
	}
	if in.SeasonPack {
		result, err = appendTargets(&next, targets, policyFor(in), true)
	} else {
		result, err = appendSubscription(&next, targets, policyFor(in), len(targets))
	}
	if err != nil || result.Count == 0 && len(next.Following) == len(s.state.Following) {
		if err == nil && approving {
			return result, s.commit(next)
		}
		return result, err
	}
	if in.StartPaused {
		for _, m := range next.Monitors {
			if _, exists := s.state.Jobs[m.ID]; exists {
				continue
			}
			j := next.Jobs[m.ID]
			updateJob(&j, "cancelled", "Paused before first search. Import an existing Deluge transfer from Activity or resume this monitor.")
			next.Jobs[m.ID] = j
		}
		return result, s.commit(next)
	}
	// Direct creation just fetched this regional window. Schedule the usual
	// daily recheck now so the first worker tick cannot invalidate Pause.
	// List imports and policy changes still need their first lookup immediately.
	if window := in.MovieWindow; window != nil && targets[0].Media.ReleaseDate == "" {
		for _, monitor := range next.Monitors {
			if _, existed := s.state.Jobs[monitor.ID]; existed {
				continue
			}
			j := next.Jobs[monitor.ID]
			j.Display.Message = "Waiting for a confirmed " + window.Region + " " + window.Type + " release date"
			j.Display.ReleaseHold = true
			j.NextAttempt = time.Now().UTC().Add(24 * time.Hour)
			next.Jobs[monitor.ID] = j
		}
	}
	if in.SeasonPack {
		group, err := ident.NewV7()
		if err != nil {
			return contract.MonitorResult{}, failure(503, "Could not create pack")
		}
		for _, monitor := range next.Monitors {
			if !sameTitle(monitor.Media, targets[0].Media) || monitor.Media.SeasonNumber != in.Season {
				continue
			}
			if prior, old := s.state.Jobs[monitor.ID]; old {
				// Never take over another monitor or submit a second pack.
				if prior.PackGroup != "" && packsOverlap(monitor.Media, targets[0].Media) || prior.PackTrial != "" || slices.Contains(in.Episodes, monitor.Media.EpisodeNumber) {
					return contract.MonitorResult{}, failure(409, "A pack or selected episode is already monitored. Review Wanted first.")
				}
				continue
			}
			j := next.Jobs[monitor.ID]
			j.PackGroup = group
			next.Jobs[monitor.ID] = j
		}
	}
	return result, s.commit(next)
}

func covers(m contract.Media, n int) bool {
	return n >= m.EpisodeNumber && n <= max(m.EpisodeNumber, m.EpisodeEnd)
}

func appendMonitors(next *state, targets []monitorRecord, policy monitorPolicy) (contract.MonitorResult, error) {
	return appendTargets(next, targets, policy, false)
}
func appendTargets(next *state, targets []monitorRecord, policy monitorPolicy, pack bool) (contract.MonitorResult, error) {
	var result contract.MonitorResult
	next.Monitors = slices.Clone(next.Monitors)
	next.Jobs = maps.Clone(next.Jobs)
	if next.Jobs == nil {
		next.Jobs = map[string]fulfillmentJob{}
	}
	var movies movieEditions
	for _, m := range targets {
		if m.Media.Kind == "movie" {
			if movies == nil {
				movies = next.movieEditions()
			}
			if edition, exists := movies.overlap(m.Media); exists {
				if edition != m.Media.MovieEdition {
					return contract.MonitorResult{}, failure(409, "Any edition overlaps a specific cut in Wanted. Review the existing monitor first.")
				}
				continue
			}
			movies[m.Media.TMDBID] = append(movies[m.Media.TMDBID], m.Media.MovieEdition)
		} else if slices.ContainsFunc(next.Monitors, func(old monitorRecord) bool {
			return overlapsTitle(m.Media, old.Media) && m.Media.SeasonNumber == old.Media.SeasonNumber && (covers(old.Media, m.Media.EpisodeNumber) || covers(m.Media, old.Media.EpisodeNumber))
		}) {
			continue
		}
		if len(next.Monitors) >= maxRequests {
			return contract.MonitorResult{}, failure(409, "The monitor list is full")
		}
		var err error
		m.ID, err = ident.NewV7()
		if err != nil {
			return contract.MonitorResult{}, failure(503, "Could not assign a monitor ID")
		}
		j, err := newJob(contract.FulfillmentRoute{Kind: m.Media.Kind, Revision: 1})
		if err != nil {
			return contract.MonitorResult{}, err
		}
		j.Independent = true
		j.Rule = &policy.Rule
		j.AutoExtension = policy.AutoExtension
		j.Upgrade, j.UpgradeScore, j.AutoReplace = policy.Upgrade, policy.UpgradeScore, policy.AutoReplace
		j.Display.Native = true
		if !pack {
			next.restoreSkips(m.Media, &j)
		}
		now := time.Now().UTC()
		schedule(&j, m.Media, now)
		if m.Media.Kind == "series" {
			m.CalendarCheck = now.Add(24 * time.Hour)
		}
		next.Monitors = append(next.Monitors, m)
		next.Jobs[m.ID] = j
		result.Count++
	}
	slices.SortStableFunc(next.Monitors, func(a, b monitorRecord) int { return strings.Compare(a.Media.ReleaseDate, b.Media.ReleaseDate) })
	return result, nil
}

func (j fulfillmentJob) canSetExtensionPolicy() bool {
	return j.Independent && j.Upgrade && j.Rule != nil && j.Rule.CopyToLibrary && j.Selection == nil && j.ReacquireFolder == 0 && j.PackGroup == "" && j.SwitchID == "" && j.StageID == "" && slices.Contains([]string{"monitoring", "cancelled", "blocked"}, j.Display.Status)
}

func (s *Service) changeMonitor(id string, in contract.MonitorWrite) (contract.MonitorResult, error) {
	if (in.Action == "reacquire" || in.Action == "reacquire_episode") && in.FutureRoute == nil {
		return s.reacquire(id, in.Revision, in.Action == "reacquire_episode")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var none contract.MonitorResult
	if (in.Action == "route_future") != (in.FutureRoute != nil) {
		return none, failure(400, "Choose a future route only for route_future")
	}
	if in.Action == "route_future" || in.Action == "clear_route" {
		return s.changeFutureRouteLocked(id, in)
	}
	if in.Action == "unfollow" || in.Action == "check_source" {
		if i := slices.IndexFunc(s.state.MovieFollowing, func(f movieFollow) bool { return f.ID == id }); i >= 0 {
			return s.changeMovieFollowLocked(i, in)
		}
		if in.Action == "check_source" {
			return none, failure(404, "Movie subscription not found")
		}
	}
	switch in.Action {
	case "unfollow", "pause_follow", "resume_follow", "check_follow":
		return s.changeFollowLocked(id, in.Revision, in.Action, time.Now())
	}
	i := slices.IndexFunc(s.state.Monitors, func(m monitorRecord) bool { return m.ID == id })
	if i < 0 {
		return none, failure(404, "Monitor not found")
	}
	j := s.state.Jobs[id]
	m := s.state.Monitors[i]
	if in.Revision != j.Display.Revision {
		return none, failure(412, "Monitor changed. Refresh before continuing.")
	}
	next := s.state
	if j.SwitchID != "" || j.StageID != "" {
		return none, failure(409, "A version change is in progress")
	}
	if in.Action == "review_stall" && j.PackGroup != "" && j.ReplaceStall {
		return s.cancelPackStallLocked(j.PackGroup)
	}
	if in.Action == "replace_stall" || in.Action == "review_stall" {
		enable := in.Action == "replace_stall"
		if enable != j.ReplaceStall {
			if enable && !j.canArmStall() {
				return none, failure(409, "Choose an active individual download with replacement attempts remaining.")
			}
			j.ReplaceStall = enable
			if enable {
				// Start observing from the next active sample after consent.
				j.Watch = nil
				j.NextAttempt = time.Time{}
			}
			j.Display.Revision++
			j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			putJob(&next, id, j)
			return contract.MonitorResult{Count: 1}, s.commit(next)
		}
		return contract.MonitorResult{Count: 1}, nil
	}
	if in.Action == "auto_extension" || in.Action == "review_extension" {
		if !j.canSetExtensionPolicy() {
			return none, failure(409, "Change extension review only on an idle upgrade monitor.")
		}
		enabled := in.Action == "auto_extension"
		if j.AutoExtension != enabled {
			j.AutoExtension = enabled
			j.Display.Revision++
			j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			putJob(&next, id, j)
			return contract.MonitorResult{Count: 1}, s.commit(next)
		}
		return contract.MonitorResult{Count: 1}, nil
	}
	if in.Action == "allow_release" {
		if err := j.allowRelease(in.Position); err != nil {
			return none, err
		}
		putJob(&next, id, j)
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	if in.Action == "split_pack" {
		if !s.state.canSplitPack(j) {
			return none, failure(409, "This episode cannot leave its pack. Check the transfer and remaining episodes.")
		}
		m.Media = next.detachEpisode(i, &j)
		schedule(&j, m.Media, time.Now().UTC())
		putJob(&next, id, j)
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	if in.Action == "remove" && slices.Contains([]string{"blocked", "cancelled", "available", "imported", "submitted", "import_failed", "needs_review"}, j.Display.Status) {
		if s.state.packRemovalBlocked(id, j) {
			return none, failure(409, "This is the only record of the pack submission. Wait for the other episodes to join it or remove their monitors first.")
		}
		next.retainSkips(m, j)
		next.Monitors = slices.Delete(slices.Clone(next.Monitors), i, i+1)
		next.Jobs = maps.Clone(next.Jobs)
		delete(next.Jobs, id)
		return contract.MonitorResult{Count: 1}, s.commit(next)
	}
	if err := applyMonitor(m, &j, in.Action, time.Now().UTC()); err != nil {
		return none, err
	}
	if in.Action == "resume" && next.approvalCancelled(id) {
		next.Monitors = slices.Clone(next.Monitors)
		next.Monitors[i].RequestID = ""
	}
	putJob(&next, id, j)
	return contract.MonitorResult{Count: 1}, s.commit(next)
}

func applyMonitor(m monitorRecord, j *fulfillmentJob, action string, now time.Time) error {
	if j.SwitchID != "" || j.StageID != "" {
		return failure(409, "A version change is in progress")
	}
	status := j.Display.Status
	switch {
	case action == "space" && j.SpaceHold && (status == "waiting" || status == "queued"):
		j.SpaceHold = false
		j.NextAttempt = time.Time{}
		updateJob(j, status, "Rechecking storage")
	case action == "check_release" && (j.Display.ReleaseHold || !released(m.Media, now)):
		return j.requestDateCheck(now)
	case action == "search" && status == "monitoring":
		if !released(m.Media, now) || !j.NextAttempt.After(now) || j.Selection != nil {
			return failure(409, "Only a released title waiting for its next search can be checked now.")
		}
		// Reuse the single search worker. A revision change also invalidates
		// any stale result without bypassing checks or clearing exclusions.
		j.NextAttempt = time.Time{}
		updateJob(j, "monitoring", "Search requested")
	case action == "restore" && j.canRestore():
		if j.Selection == nil {
			f := j.Published.Fallback
			j.VideoKey = f.VideoKey
			selection := f.Selection
			j.Selection = &selection
			j.SelectedScore = j.Installed.Score
			j.SelectedTier = j.Installed.Tier
			j.Hash, j.ClientBinding, j.ImportMode, j.Usenet = f.Hash, f.ClientBinding, "copy", j.Published.Usenet
		}

		j.queueOriginalRestore()
	case action == "poll" && status == "waiting" && j.PollErrors > 0 && j.NextAttempt.After(now):
		j.requestPoll()
	case action == "replace" && j.canReplace():
		j.replace(false)
	case action == "pause" && (status == "monitoring" || status == "queued"):
		updateJob(j, "cancelled", "Monitoring paused")
	case action == "retry" && status == "available" && j.recoveryOnly():
		return failure(409, "Check files before starting a replacement for a missing video.")
	case action == "retry" && status == "available" && j.PackGroup != "" && j.Selection != nil:
		j.NextAttempt = time.Time{}
		updateJob(j, "waiting", "Checking the original season pack")
	case action == "resume" && status == "cancelled", action == "retry" && (status == "blocked" || status == "available"):
		j.Searches = 0
		j.SearchFailures = 0
		j.Selection = nil
		schedule(j, m.Media, now)
	case (action == "retry" || action == "retry_imports" || action == "change_extension") && status == "import_failed":
		if j.MovieSet != nil {
			return failure(409, "Check movie parts before retrying repair.")
		}
		if action == "change_extension" {
			if j.extensionChange() == "" {
				return failure(409, "Review a verified upgrade before changing extensions.")
			}
			j.ExtensionApproved = true
		}
		if j.Selection == nil || j.Hash == "" || j.ImportMode == "" {
			return failure(409, "The original transfer is unavailable.")
		}
		j.PollErrors = 0
		j.Watch = nil
		j.NextAttempt = time.Time{}
		updateJob(j, "waiting", "Checking the original transfer")
	default:
		return failure(409, "That action is unavailable for the current state")
	}
	return nil
}

func (j fulfillmentJob) canRebind() bool {
	return !j.Upgrade && j.idleMonitor()
}

func (j fulfillmentJob) idleMonitor() bool {
	return j.ReacquireFolder == 0 && j.Independent && j.Rule != nil && j.Hash == "" && j.PackTrial == "" && j.PackGroup == "" && j.SwitchID == "" &&
		slices.Contains([]string{"monitoring", "cancelled", "blocked"}, j.Display.Status)
}

// Batch writes share the same state transitions as single writes. Stage the
// reviewed revisions in one private map before committing any changes.
func (s *Service) batchMonitors(ctx context.Context, in contract.MonitorBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if len(in.Targets) < 1 || len(in.Targets) > 100 || (in.Action == "connections") != (in.Connections != nil) || (in.Action == "profile") != (in.Profile != nil) || !slices.Contains([]string{"pause", "resume", "restore", "poll", "search", "profile", "space", "retry_imports", "connections", "try_pack", "release", "refresh_movies", "schedule_metadata", "add_tag", "remove_tag", "route_tags"}, in.Action) {
		return none, failure(400, "Select an action and 1 to 100 monitors")
	}
	if (in.Action == "schedule_metadata") != (in.Frequency != "") || !slices.Contains([]string{"", "manual", "daily", "weekly"}, in.Frequency) {
		return none, failure(400, "Select a metadata schedule")
	}
	if (in.Action == "release") != (in.Release != nil) || in.Release != nil && (in.Release.Original == (in.Release.Window != nil) || !validWindow("movie", in.Release.Window)) {
		return none, failure(400, "Choose the original release or one regional release")
	}
	ids := make(map[string]int, len(in.Targets))
	for _, t := range in.Targets {
		if t.ID == "" || t.Revision < 1 || ids[t.ID] != 0 {
			return none, failure(400, "Choose each monitor just once with its current revision")
		}
		ids[t.ID] = t.Revision
	}
	if in.Action == "route_tags" && in.RoutesRevision < 1 || in.Action != "route_tags" && in.RoutesRevision != 0 {
		return none, failure(400, "Use a current profile revision when routing by tag")
	}
	if in.Action == "add_tag" || in.Action == "remove_tag" || in.Action == "route_tags" {
		return s.tagMonitors(in)
	}
	if in.Tag != "" {
		return none, failure(400, "Tags require a tag action")
	}
	if in.Action == "refresh_movies" {
		return s.refreshMovies(ctx, ids)
	}
	if in.Action == "try_pack" {
		return s.groupEpisodes(ctx, ids)
	}
	// Resolve both revisions once over HTTP, outside the discovery lock.
	// Each subsequent dispatch still rechecks its exact bindings.
	var endpoints contract.MovieAutomationSettings
	if c := in.Connections; c != nil {
		if !validBinding.MatchString(c.SourceBinding) || !validBinding.MatchString(c.ClientBinding) {
			return none, failure(400, "Select an indexer and a download client")
		}
		endpoints = s.movieSettings(ctx)
		if !endpoints.EndpointsAvailable {
			return none, failure(503, "Could not verify transfer settings")
		}
		if !compatibleEndpoints(endpoints.Endpoints, &acquisition.MovieRule{AlternateClient: c.AlternateClient, AdditionalSources: c.AdditionalSources, SourceBinding: c.SourceBinding, ClientBinding: c.ClientBinding}) {
			return none, failure(409, "Connections changed or use different protocols. Review the current indexer and client.")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	next := s.state
	var limits acquisition.QualityLimits
	if choice := in.Profile; choice != nil {
		if choice.Revision != next.Profiles.Revision {
			return none, failure(412, "Saved profiles changed. Review the current profile before applying.")
		}
		idx := slices.IndexFunc(next.Profiles.Items, func(p contract.ReleaseProfile) bool { return p.Name == choice.Name })
		if idx < 0 {
			return none, failure(404, "Saved profile not found")
		}
		limits = next.Profiles.Items[idx].QualityLimits
	}
	revisedRule := func(rule acquisition.MovieRule) (acquisition.MovieRule, error) {
		if c := in.Connections; c != nil {
			if rule.CopyToLibrary && !endpoints.CanImport {
				return rule, failure(409, "Configure download and library folders before changing import connections")
			}
			rule.SourceBinding, rule.ClientBinding = c.SourceBinding, c.ClientBinding
			rule.AlternateClient = c.AlternateClient
			rule.AdditionalSources = c.AdditionalSources
		} else {
			if limits.RequiredAudioLanguages != "" && !rule.CopyToLibrary {
				return rule, failure(409, "Audio language checks require library imports on every selection.")
			}
			rule.QualityLimits = limits
		}
		return rule, nil
	}
	count := 0
	if in.Profile != nil && in.Profile.Future || in.Connections != nil && in.Connections.Future {
		next.Following = slices.Clone(next.Following)
		for i, f := range next.Following {
			rev, ok := ids[f.ID]
			if !ok {
				continue
			}
			if rev != f.Revision {
				return none, failure(412, "Subscription changed. Review it again.")
			}
			delete(ids, f.ID)
			if f.RouteTag != "" && in.Profile != nil {
				return none, failure(409, "Turn off automatic tag routing before changing the fixed profile.")
			}
			rule, err := revisedRule(f.Rule)
			if err != nil {
				return none, err
			}
			if sameRule(&rule, &f.Rule) {
				continue
			}
			f.Rule = rule
			if !f.monitorPolicy.valid() {
				return none, failure(409, "This profile cannot meet the subscription’s upgrade target. Choose a compatible profile.")
			}
			f.Revision++
			next.Following[i] = f
			count++
		}
	} else {
		next.Jobs = maps.Clone(next.Jobs)
		if in.Release != nil || in.Action == "schedule_metadata" {
			next.Monitors = slices.Clone(next.Monitors)
		}
		for i, m := range next.Monitors {
			rev, ok := ids[m.ID]
			if !ok {
				continue
			}
			j := next.Jobs[m.ID]
			if rev != j.Display.Revision {
				return none, failure(412, "A selected monitor changed. Refresh and review your selection.")
			}
			delete(ids, m.ID)
			if in.Action == "schedule_metadata" {
				if !j.canReschedule(m.Media) {
					return none, failure(409, "Choose active or paused individual movie searches")
				}
				if m.Metadata == nil && in.Frequency == "manual" || m.Metadata != nil && m.Metadata.Frequency == in.Frequency {
					continue
				}
				next.Monitors[i].Metadata = metadataPlan(in.Frequency, now)
				j.Display.Revision++
				j.Display.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
			} else if in.Release != nil {
				if !j.canReschedule(m.Media) {
					return none, failure(409, "Only active or paused individual movie searches can change release dates")
				}
				if !j.rescheduleMovie(&next.Monitors[i].Media, in.Release.Window) {
					continue
				}
			} else if in.Profile != nil || in.Connections != nil {
				if in.Connections != nil && !j.canRebind() {
					return none, failure(409, "Only individual searches without transfers or upgrades can change connections")
				}
				rule, err := revisedRule(*j.Rule)
				if err != nil {
					return none, err
				}
				changed, err := updateSearchRule(&j, m.Media, rule, now, false)
				if err != nil {
					return none, err
				}
				if !changed {
					continue
				}
			} else if err := applyMonitor(m, &j, in.Action, now); err != nil {
				return none, err
			}
			next.Jobs[m.ID] = j
			count++
		}
	}
	if len(ids) > 0 {
		return none, failure(404, "A selected monitor no longer exists")
	}
	if count == 0 {
		return none, nil
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: count}, nil
}
func mediaIdentity(m contract.Media) catalog.MediaIdentity {
	return catalog.MediaIdentity{MovieEdition: m.MovieEdition, Kind: m.Kind, TMDBID: m.TMDBID, TVDBID: m.TVDBID, Season: m.SeasonNumber, Episode: m.EpisodeNumber}
}

func (s *Service) linkedFolderID(m contract.Media) string {
	root, folder := (processing.Movie{Title: m.Title, Year: m.Year, Shared: s.roots.shared}).LinkedFolder()
	return catalog.LibraryItemID("series", root, folder)
}

func (s *Service) monitorAvailability(ctx context.Context, m contract.Media, j fulfillmentJob) string {
	if (j.Restoring || j.ReacquireFolder != 0) && !j.Independent {
		s.mu.Lock()
		conflict := getRoute(s.state, m.Kind).Enabled || monitorsTitle(s.state, m)
		s.mu.Unlock()
		if conflict {
			return "managed"
		}
	}
	if s.catalog == nil {
		return "unknown"
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	if j.ReacquireFolder != 0 {
		if j.Published == nil || j.Published.Library.VacantFolder(s.roots.library) != j.ReacquireFolder {
			return "changed"
		}
		if j.LinkedMovie && !s.prepareMovieExchange(ctx, m, j.Published.Library, j.Published.Library, true, j.Published.MovieRecoveryProof) {
			return "link_changed"
		}
		j.Installed = nil
		j.Restoring = true
	}
	if j.Installed != nil {
		if !j.Upgrade {
			return "changed"
		}
		switch j.Installed.File.Health(s.roots.library) {
		case "unavailable":
			return "unknown"
		case "verified":
		default:
			return "changed"
		}
		target.RawQuery += "&upgrade=true"
	}
	identity := mediaIdentity(m)
	q := catalog.AvailabilityQuery{Items: []catalog.MediaIdentity{identity}}
	if j.Restoring && j.LinkedSeriesID != "" && j.linkedRecovery() {
		ino := j.Published.Library.SeriesInode(s.roots.library)
		if ino == 0 {
			return "link_changed"
		}
		q.RecoverSeries = &catalog.SeriesRecovery{ItemID: j.LinkedSeriesID, Inode: ino}
	}
	for ep := m.EpisodeNumber + 1; ep <= m.EpisodeEnd; ep++ {
		entry := identity
		entry.Episode = ep
		q.Items = append(q.Items, entry)
	}
	var matches catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", q, &matches) != nil || len(matches.Items) != len(q.Items) {
		return "unknown"
	}
	linked := j.LinkedSeriesID
	if m.UseLinkedSeries {
		linked = s.linkedFolderID(m)
	}
	state := matches.Items[0].State
	for i, match := range matches.Items {
		if j.LinkedMovie && !j.Restoring && (j.Installed == nil || match.LinkedMovieKey == "" || match.LinkedMovieKey != movieFileKey(j.Installed.File)) {
			return "link_changed"
		}
		if linked != "" && match.LinkedSeriesID != linked {
			return "link_changed"
		}
		if match.MediaIdentity != q.Items[i] || match.State == "unknown" {
			return "unknown"
		}
		if match.State != state {
			state = "partial"
		}
	}
	if j.Installed != nil {
		switch state {
		case "upgrade_clear":
			return "no_match"
		case "managed":
			return "managed"
		default:
			return "unknown"
		}
	}
	if state == "on_server" && m.MovieEdition != "" && !slices.Contains(matches.Items[0].MovieEditions, m.MovieEdition) {
		return "edition_unknown"
	}
	return state
}

func validMonitor(m monitorRecord) bool {
	if m.Metadata != nil && (m.Media.Kind != "movie" || !validMetadataPlan(m.Metadata)) {
		return false
	}
	if m.Media.UseLinkedSeries && (m.Media.Kind != "series" || strings.Contains(m.Media.FilenameTemplate, "{id}")) {
		return false
	}
	if !validDailyMapping(m.Media) || !validPackSpan(m.Media) || !validBroadcast(m.Media) || !medianame.ValidEdition(m.Media.Kind, m.Media.MovieEdition) || !processing.ValidTemplate(m.Media.FilenameTemplate, m.Media.Kind == "series") || !validAbsolute(m.Media) {
		return false
	}
	if m.Media.DailyTitle != "" || m.Media.DailyEpisodeID != 0 {
		if !m.Media.Daily || m.Media.DailyEpisodeID < 1 || m.Media.ReleaseDate == "" || m.Media.EpisodeEnd != 0 || m.Media.DailyPart != 0 || m.Media.DailyMapping != nil || m.Media.DailyTitle != "" && !medianame.ValidDailyTitle(m.Media.DailyTitle) {
			return false
		}
	}
	if m.Media.DailyPart != 0 && (!m.Media.Daily || m.Media.DailyPart < 1 || m.Media.DailyPart > 99 || m.Media.ReleaseDate == "") {
		return false
	}
	if m.Media.Daily && (m.Media.Kind != "series" || m.Media.SeasonNumber < 1 || m.Media.EpisodeEnd != 0 && m.Media.DailyPart+m.Media.EpisodeEnd-m.Media.EpisodeNumber > 99) {
		return false
	}
	if !validSearchTitle(m.Media.Kind, m.Media.SearchTitle) || !validAirTime(m.Media.Kind, m.Media.AirTime) || m.Media.AirTime != nil && m.Media.EpisodeEnd > 0 || !m.validTags() || !validWindow(m.Media.Kind, m.Media.MovieWindow) {
		return false
	}
	v := m.Media
	if v.ReleaseDate != "" {
		if _, err := time.Parse(time.DateOnly, v.ReleaseDate); err != nil {
			return false
		}
	}
	if v.EpisodeEnd != 0 && (v.Kind != "series" || v.SeasonNumber <= 0 || v.EpisodeEnd <= v.EpisodeNumber || v.EpisodeEnd > 9999 || v.EpisodeEnd-v.EpisodeNumber >= 8) {
		return false
	}
	return movieYear.MatchString(v.Year) && v.TMDBID > 0 && v.Title != "" && ((v.Kind == "movie" && v.SeasonNumber == 0 && v.EpisodeNumber == 0) || (v.Kind == "series" && v.SeasonNumber >= 0 && v.SeasonNumber <= 999 && v.EpisodeNumber > 0 && v.EpisodeNumber <= 9999))
}

// A schedule or inventory hold is committed with the monitor it describes.
// A stale read must not overwrite a pause, removal or rule change.
func (s *Service) holdMonitor(r contract.Request, j fulfillmentJob, m contract.Media, now time.Time, status, message string, delay time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Jobs[r.ID]
	if current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision {
		return true, nil
	}
	updateJob(&j, status, message)
	j.NextAttempt = time.Time{}
	if delay > 0 {
		j.NextAttempt = now.UTC().Add(delay)
	}
	next := s.state
	next.Monitors = slices.Clone(next.Monitors)
	for i := range next.Monitors {
		if next.Monitors[i].ID == r.ID {
			next.Monitors[i].Media = m
		}
	}
	putJob(&next, r.ID, j)
	// If every episode was already present or blocked, no remaining
	// search will enter trySeasonPack to release this trial.
	if j.PackTrial != "" && status != "monitoring" {
		next.finishIdleTrial(j.PackTrial)
	}
	return true, s.commit(next)
}

func (s *Service) checkMonitor(ctx context.Context, r *contract.Request, j fulfillmentJob, now time.Time) (bool, error) {
	m := r.Media
	deferJob := func(status, message string, delay time.Duration) (bool, error) {
		return s.holdMonitor(*r, j, m, now, status, message, delay)
	}
	if j.ReacquireFolder == 0 && j.Installed != nil && len(j.Versions) >= backupLimit {
		return deferJob("blocked", backupsFull, 0)
	}
	switch s.monitorAvailability(ctx, m, j) {
	case "edition_unknown":
		return deferJob("blocked", "This movie is already present, but the requested edition could not be confirmed. Review the library.", 0)
	case "partial":
		return deferJob("blocked", "Only part of this range is missing. Check your library and select individual episodes.", 0)
	case "link_changed":
		return deferJob("blocked", "Cannot verify the linked library item. Review the match in Library before retrying.", 0)
	case "changed":
		return deferJob("blocked", "Original import changed or moved. Review the library before retrying.", 0)
	case "no_match":
		return false, nil
	case "on_server":
		return deferJob("available", "Already in the library", 0)
	case "managed":
		return deferJob("blocked", "An external manager already tracks this title.", 0)
	default:
		return deferJob("monitoring", "Unable to confirm a missing file. Checking again in 30 minutes.", 30*time.Minute)
	}
}

// An omitted batch start retains the original whole-season contract.
func packFirst(m contract.Media) int {
	if m.AbsolutePackStart != 0 {
		return m.AbsolutePackStart
	}
	if len(m.BatchEpisodes) > 0 {
		return m.AbsolutePackEnd - len(m.BatchEpisodes) + 1
	}
	return m.AbsoluteStart
}

func packIncludes(m contract.Media, episode int) bool {
	if m.AbsolutePackEnd == 0 {
		return true
	}
	if len(m.BatchEpisodes) > 0 {
		return episode > 0 && slices.Contains(m.BatchEpisodes, episode)
	}
	n := m.AbsoluteStart + episode - 1
	return n >= packFirst(m) && n <= m.AbsolutePackEnd
}

func sameBatch(a, b contract.Media) bool {
	if a.PackSpan != nil || b.PackSpan != nil {
		return a.PackSpan != nil && b.PackSpan != nil && samePackScope(a, b) && a.PackSpan.Snapshot == b.PackSpan.Snapshot && slices.Equal(a.PackSpan.BoxEpisodeCounts, b.PackSpan.BoxEpisodeCounts)
	}
	return a.BatchFirstEpisode == b.BatchFirstEpisode && slices.Equal(a.BatchEpisodes, b.BatchEpisodes) && a.AbsoluteGroup == b.AbsoluteGroup && a.AbsoluteStart == b.AbsoluteStart && a.AbsolutePackStart == b.AbsolutePackStart && a.AbsolutePackEnd == b.AbsolutePackEnd
}

func packsOverlap(a, b contract.Media) bool {
	if a.AbsolutePackStart == 0 || b.AbsolutePackStart == 0 || a.AbsoluteStart != b.AbsoluteStart {
		return true
	}
	return a.AbsolutePackStart <= b.AbsolutePackEnd && b.AbsolutePackStart <= a.AbsolutePackEnd
}

func validBatch(m contract.Media) bool {
	first := packFirst(m)
	return m.AbsoluteStart > 0 && first > 0 && (len(m.BatchEpisodes) > 0 || first >= m.AbsoluteStart) && m.AbsolutePackEnd > first && m.AbsolutePackEnd <= 9999 && m.AbsolutePackEnd-first < 250
}

func matchesAbsoluteSeason(m contract.Media, season contract.Season) bool {
	if !validBatch(m) {
		return false
	}
	// season() rejects duplicate and nonpositive episode numbers.
	count := 0
	for _, ep := range season.Episodes {
		if packIncludes(m, ep.Number) {
			count++
		}
	}
	expected := m.AbsolutePackEnd - packFirst(m) + 1
	for _, n := range m.BatchEpisodes {
		if n == 0 {
			expected--
		}
	}
	return count == expected && (m.AbsolutePackStart != 0 || count == len(season.Episodes))
}

func validAbsolute(m contract.Media) bool {
	if len(m.BatchEpisodes) > 0 {
		if !validBatchSlots(m) || m.AbsolutePosition != packFirst(m)+slices.Index(m.BatchEpisodes, m.EpisodeNumber) {
			return false
		}
	} else if m.BatchFirstEpisode != 0 || m.AbsolutePosition != 0 && m.AbsolutePackEnd != 0 {
		return false
	}
	if m.AbsolutePosition != 0 && (m.AbsoluteGroup == "" || m.AbsolutePosition < 1 || m.AbsolutePosition > 9999 || m.AbsoluteStart > 9999 || m.EpisodeNumber > 9999 || m.EpisodeNumber == 1 && m.AbsolutePosition != m.AbsoluteStart) {
		return false
	}
	if m.AbsoluteGroup != "" && (m.AbsoluteEpisodeID <= 0 || m.AbsoluteStart == 0 || !orderKey.MatchString(m.AbsoluteGroup)) || m.AbsoluteGroup == "" && m.AbsoluteEpisodeID != 0 {
		return false
	}
	if (m.AbsolutePackStart != 0 || m.AbsolutePackEnd != 0) && (!validBatch(m) || !packIncludes(m, m.EpisodeNumber)) {
		return false
	}
	return m.AbsoluteStart == 0 || (m.AbsoluteStart > 0 && m.AbsoluteStart <= 9999 && m.Kind == "series" && m.SeasonNumber > 0 && m.EpisodeNumber > 0 && (m.AbsolutePosition > 0 || m.EpisodeNumber <= 10000-m.AbsoluteStart) && m.EpisodeEnd == 0 && !m.Daily)
}
