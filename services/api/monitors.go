package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type CollectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
}
type SeriesSearchInput struct {
	CollectionInput
	GroupID string `query:"group_id" pattern:"^[a-fA-F0-9]{24}(:[a-fA-F0-9]{24})?$" doc:"Preview a listed TMDB order or one of its sequences using the returned group_id."`
}
type RequestCollectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
	Body          contract.CollectionSelection
}
type SeasonInput struct {
	Coverage      bool   `query:"coverage" doc:"Include episode inventory matches when permitted."`
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
	Season        int    `path:"season" minimum:"0" maximum:"999"`
}
type SkipListInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Query         string `query:"query" maxLength:"120"`
	Cursor        string `query:"cursor" maxLength:"8192"`
	Limit         int    `query:"limit" minimum:"1" maximum:"25" default:"10"`
}
type HistoryInput struct {
	SkipListInput
	Failures bool `query:"failures" doc:"Show only failures and interruptions, including those followed by a successful retry."`
}
type AllowSkipInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.AllowSkip
}
type MonitorListInput struct {
	Tag           string `query:"tag" maxLength:"32" doc:"Match this exact tag before pagination. Use - for untagged monitors."`
	Cursor        string `query:"cursor" maxLength:"8192" doc:"Opaque cursor from Link. Omit offset."`
	Kind          string `query:"kind" enum:"movie,series"`
	Status        string `query:"status" enum:"skipped,searching,upcoming,active,submitted,available,attention,import_failed,stalled,client_unavailable,space_hold,paused,manager_paused,missing,changed,inaccessible,stream_issues,video_conversion,audio_conversion,embedded_subtitles"`
	Query         string `query:"query" maxLength:"120" doc:"Match title, episode name, year, quality or episode code across all monitors before pagination"`
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Offset        int    `query:"offset" minimum:"0" maximum:"5000" default:"0"`
	Limit         int    `query:"limit" minimum:"1" maximum:"100" default:"25"`
}
type NamingInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.NamingSelection
}

type MonitorBatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.MonitorBatch
}
type FileScheduleInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.CheckSchedule
}
type MonitorAddInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.MonitorInput
}
type SonarrMonitorInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.SonarrMonitorSelection
}
type ManagerSelectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.ManagerSelection
}
type MovieSelectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.MovieMonitorSelection
}
type DelugeReviewInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.DelugeReview
}
type DelugeFollowInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.DelugeFollowWrite
}
type LocalImportsInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
}
type MatchLocalImportsInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LocalImportMatchInput
}
type LocalImportSelectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LocalImportSelection
}
type LocalImportWriteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LocalImportWrite
}
type WantedDelugeScanInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.WantedDelugeScan
}
type WantedDelugeBatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.WantedDelugeBatch
}
type DelugeBatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.DelugeImportBatch
}
type AnnouncementInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.AnnouncementWrite
}
type LibraryUpgradeReviewInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LibraryUpgradeReview
}
type LibraryUpgradeBatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LibraryUpgradeBatch
}
type UpgradeReviewInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.UpgradeReview
}
type UpgradeBatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.UpgradeBatch
}
type VersionsInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
}
type ReplacePackInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.PackReplacement
}
type PackOptionsInput struct {
	VersionsInput
	Season int `query:"season" minimum:"1" maximum:"999" doc:"Season within the release. Defaults to the monitor's season."`
}
type ExtendPackInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.PackSelection
}
type MonitorFolderInput struct {
	VersionsInput
	IfMatch string `header:"If-Match" required:"false"`
	Body    contract.MovieFolderApproval
}
type ChangeVersionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.VersionAction
}
type MonitorEditInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.MonitorRuleInput
}
type MonitorChangeInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.MonitorAction
}

func registerMonitors(hapi huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := func(id, method, path, summary string) huma.Operation {
		limit := int64(8192)
		switch id {
		case "enable-library-upgrades", "enable-local-upgrades", "change-monitor-version", "monitor-selected-movies", "request-collection", "stage-manager-wanted":
			limit = 128 << 10
		case "stage-sonarr-episodes", "add-monitors", "edit-monitor-rule", "preview-monitor":
			limit = 65536
		}
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/" + path, Summary: summary, Tags: []string{"Monitoring"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 412, 422, 428, 503}, MaxBodyBytes: limit}
	}
	huma.Register(hapi, op("get-collection", "GET", "discovery/collections/{id}", "List films and request status in release order"), func(ctx context.Context, i *CollectionInput) (*connectionOutput[contract.Collection], error) {
		return discoveryCall[contract.Collection](ctx, cfg, verifier, client, base.JoinPath("v1", "collections", strconv.Itoa(i.ID)), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("request-collection", "POST", "requests/collections/{id}", "Request selected films together under your account policy"), func(ctx context.Context, i *RequestCollectionInput) (*connectionOutput[contract.CollectionResult], error) {
		return discoveryCall[contract.CollectionResult](ctx, cfg, verifier, client, base.JoinPath("v1", "collections", strconv.Itoa(i.ID), "requests"), "POST", i.Authorization, i.Body, false)
	})
	monitors := base.JoinPath("v1", "monitors")
	huma.Register(hapi, op("list-fulfillment-history", "GET", "fulfillment-history", "Review recent monitor and request job changes, newest first"), func(ctx context.Context, i *HistoryInput) (*pageOutput[contract.FulfillmentPage], error) {
		u := base.JoinPath("v1", "fulfillment-history")
		q := url.Values{"query": {i.Query}, "limit": {strconv.Itoa(i.Limit)}, "failures": {strconv.FormatBool(i.Failures)}}
		if i.Cursor != "" {
			q.Set("cursor", i.Cursor)
		}
		u.RawQuery = q.Encode()
		return paged(discoveryCall[contract.FulfillmentPage](ctx, cfg, verifier, client, u, "GET", i.Authorization, nil, true))
	})
	huma.Register(hapi, op("list-skipped-releases", "GET", "skipped-releases", "Review skipped releases on current and removed monitors"), func(ctx context.Context, i *SkipListInput) (*pageOutput[contract.SkipPage], error) {
		u := base.JoinPath("v1", "skipped-releases")
		q := url.Values{"query": {i.Query}, "limit": {strconv.Itoa(i.Limit)}}
		if i.Cursor != "" {
			q.Set("cursor", i.Cursor)
		}
		u.RawQuery = q.Encode()
		return paged(discoveryCall[contract.SkipPage](ctx, cfg, verifier, client, u, "GET", i.Authorization, nil, true))
	})
	huma.Register(hapi, op("allow-retired-release", "PUT", "skipped-releases/{id}/allow", "Allow a skipped season pack or a release from a removed monitor"), func(ctx context.Context, i *AllowSkipInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, base.JoinPath("v1", "skipped-releases", i.ID, "allow"), "PUT", i.Authorization, contract.AllowSkipWrite{AllowSkip: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("get-series-search-options", "GET", "discovery/series/{id}/search-options", "Review alternate titles, TMDB absolute episode order and regular-season numbering estimates"), func(ctx context.Context, i *SeriesSearchInput) (*connectionOutput[contract.SeriesSearchOptions], error) {
		target := base.JoinPath("v1", "series", strconv.Itoa(i.ID), "search-options")
		if i.GroupID != "" {
			target.RawQuery = url.Values{"group_id": {i.GroupID}}.Encode()
		}
		return discoveryCall[contract.SeriesSearchOptions](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("get-series-season", "GET", "discovery/series/{id}/seasons/{season}", "List a season's episodes and announced air dates"), func(ctx context.Context, i *SeasonInput) (*connectionOutput[contract.Season], error) {
		target := base.JoinPath("v1", "series", strconv.Itoa(i.ID), "seasons", strconv.Itoa(i.Season))
		if i.Coverage {
			target.RawQuery = "coverage=true"
		}
		return discoveryCall[contract.Season](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("list-monitors", "GET", "monitors", "List direct movie and episode monitors in calendar order"), func(ctx context.Context, i *MonitorListInput) (*pageOutput[contract.Monitors], error) {
		u := *monitors
		q := url.Values{"kind": {i.Kind}, "status": {i.Status}, "query": {i.Query}, "limit": {strconv.Itoa(i.Limit)}}
		if i.Tag != "" {
			q.Set("tag", i.Tag)
		}
		if i.Cursor != "" {
			if i.Offset != 0 {
				return nil, huma.Error422UnprocessableEntity("Choose either cursor or offset")
			}
			q.Set("cursor", i.Cursor)
		} else if i.Offset > 0 {
			q.Set("offset", strconv.Itoa(i.Offset))
		}
		u.RawQuery = q.Encode()
		return paged(discoveryCall[contract.Monitors](ctx, cfg, verifier, client, &u, "GET", i.Authorization, nil, true))
	})
	huma.Register(hapi, op("list-local-import-files", "GET", "monitors/local-imports/files", "List videos in the imports folder for administrator review"), func(ctx context.Context, i *LocalImportsInput) (*connectionOutput[contract.LocalImportFiles], error) {
		return discoveryCall[contract.LocalImportFiles](ctx, cfg, verifier, client, monitors.JoinPath("local-imports", "files"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("list-local-import-jobs", "GET", "monitors/local-imports/jobs", "List current and recent local import jobs"), func(ctx context.Context, i *LocalImportsInput) (*connectionOutput[contract.LocalImportJobs], error) {
		return discoveryCall[contract.LocalImportJobs](ctx, cfg, verifier, client, monitors.JoinPath("local-imports", "jobs"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("match-local-imports", "POST", "monitors/local-imports/match", "Suggest TMDB identities for selected local videos without importing them"), func(ctx context.Context, i *MatchLocalImportsInput) (*connectionOutput[contract.LocalImportMatches], error) {
		return discoveryCall[contract.LocalImportMatches](ctx, cfg, verifier, client, monitors.JoinPath("local-imports", "match"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("review-local-imports", "POST", "monitors/local-imports/review", "Check local movie and episode files and preview library destinations"), func(ctx context.Context, i *LocalImportSelectionInput) (*connectionOutput[contract.LocalImportReview], error) {
		return discoveryCall[contract.LocalImportReview](ctx, cfg, verifier, client, monitors.JoinPath("local-imports", "review"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("queue-local-imports", "PUT", "monitors/local-imports", "Queue a confirmed batch of reviewed local videos"), func(ctx context.Context, i *LocalImportWriteInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("local-imports"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("follow-request-in-deluge", "PUT", "monitors/deluge-imports/follow", "Watch a Deluge queue for an approved request or stop watching"), func(ctx context.Context, i *DelugeFollowInput) (*connectionOutput[contract.DelugeFollow], error) {
		return discoveryCall[contract.DelugeFollow](ctx, cfg, verifier, client, monitors.JoinPath("deluge-imports", "follow"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("find-wanted-in-deluge", "POST", "monitors/deluge-imports/scan", "Scan completed Deluge transfers for Wanted monitors and approved requests"), func(ctx context.Context, i *WantedDelugeScanInput) (*connectionOutput[contract.WantedDelugePage], error) {
		return discoveryCall[contract.WantedDelugePage](ctx, cfg, verifier, client, monitors.JoinPath("deluge-imports", "scan"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("queue-wanted-from-deluge", "PUT", "monitors/deluge-imports/scan", "Queue reviewed videos from multiple completed Deluge transfers"), func(ctx context.Context, i *WantedDelugeBatchInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("deluge-imports", "scan"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("review-deluge-import", "POST", "monitors/deluge-imports/review", "Match completed Deluge videos to a title, Wanted monitors or approved requests"), func(ctx context.Context, i *DelugeReviewInput) (*connectionOutput[contract.DelugeImportReview], error) {
		return discoveryCall[contract.DelugeImportReview](ctx, cfg, verifier, client, monitors.JoinPath("deluge-imports", "review"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("queue-deluge-import", "PUT", "monitors/deluge-imports", "Queue reviewed Deluge files for import without submitting a new transfer"), func(ctx context.Context, i *DelugeBatchInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("deluge-imports"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("configure-announcements", "PUT", "monitors/announcements", "Configure release announcements for one source and media kind"), func(ctx context.Context, i *AnnouncementInput) (*connectionOutput[contract.FeedStatus], error) {
		return discoveryCall[contract.FeedStatus](ctx, cfg, verifier, client, monitors.JoinPath("announcements"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("schedule-file-checks", "PUT", "monitors/file-checks/schedule", "Schedule library checks and optional restoration from original torrents in UTC"), func(ctx context.Context, i *FileScheduleInput) (*connectionOutput[contract.FileChecks], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.FileChecks](ctx, cfg, verifier, client, monitors.JoinPath("file-checks", "schedule"), "PUT", i.Authorization, contract.ScheduleWrite{CheckSchedule: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("review-library-upgrades", "POST", "monitors/library-upgrades/review", "Check matched library movies and episodes for upgrade monitoring"), func(ctx context.Context, i *LibraryUpgradeReviewInput) (*connectionOutput[contract.LibraryUpgradeReport], error) {
		return discoveryCall[contract.LibraryUpgradeReport](ctx, cfg, verifier, client, monitors.JoinPath("library-upgrades", "review"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("enable-library-upgrades", "PUT", "monitors/library-upgrades", "Start upgrades or recovery for reviewed library movies and episodes"), func(ctx context.Context, i *LibraryUpgradeBatchInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("library-upgrades"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("review-local-upgrades", "POST", "monitors/upgrades/review", "Inspect local videos and manager conflicts before authorizing upgrades"), func(ctx context.Context, i *UpgradeReviewInput) (*connectionOutput[contract.UpgradeReport], error) {
		return discoveryCall[contract.UpgradeReport](ctx, cfg, verifier, client, monitors.JoinPath("upgrades", "review"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("enable-local-upgrades", "PUT", "monitors/upgrades", "Authorize resolution, source or score upgrades for up to twelve verified local videos"), func(ctx context.Context, i *UpgradeBatchInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("upgrades"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("batch-monitors", "POST", "monitors/batch", "Apply one action to up to 100 reviewed monitors in a single state change"), func(ctx context.Context, i *MonitorBatchInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("batch"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("check-monitor-streams", "POST", "monitors/check-streams", "Inspect verified monitor and approved movie imports without starting repairs or downloads"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.FileReport], error) {
		return discoveryCall[contract.FileReport](ctx, cfg, verifier, client, monitors.JoinPath("check-streams"), "POST", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("check-monitor-files", "POST", "monitors/check-files", "Check monitored library videos for missing, changed or inaccessible files"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.FileReport], error) {
		return discoveryCall[contract.FileReport](ctx, cfg, verifier, client, monitors.JoinPath("check-files"), "POST", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("stage-sonarr-episodes", "POST", "monitors/sonarr-episodes", "Stage selected Sonarr gaps and an optional subscription for new episodes, all paused"), func(ctx context.Context, i *SonarrMonitorInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("sonarr-episodes"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("stage-manager-wanted", "POST", "monitors/manager-selection", "Stage missing Radarr movies and Sonarr series as paused monitors"), func(ctx context.Context, i *ManagerSelectionInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath("manager-selection"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("monitor-selected-movies", "POST", "monitors/movie-selection", "Monitor selected movies from a TMDB list or collection"), func(ctx context.Context, i *MovieSelectionInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, movieSourceClient(client), monitors.JoinPath("movie-selection"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("preview-monitor", "POST", "monitors/preview", "Preview a released movie, episode or season pack without starting a monitor or transfer"), func(ctx context.Context, i *MonitorAddInput) (*connectionOutput[contract.MoviePreview], error) {
		return discoveryCall[contract.MoviePreview](ctx, cfg, verifier, client, monitors.JoinPath("preview"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("preview-library-names", "POST", "monitors/naming", "Preview relative import names without searching or writing files"), func(ctx context.Context, i *NamingInput) (*connectionOutput[contract.NamingPreview], error) {
		return discoveryCall[contract.NamingPreview](ctx, cfg, verifier, client, monitors.JoinPath("naming"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("add-monitors", "POST", "monitors", "Monitor a movie, select episodes, or follow a season or entire series"), func(ctx context.Context, i *MonitorAddInput) (*connectionOutput[contract.MonitorResult], error) {
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors, "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("review-pack-replacement", "GET", "monitors/{id}/pack/replacement", "Review failed or active episodes and preserved files before changing packs"), func(ctx context.Context, i *VersionsInput) (*connectionOutput[contract.PackReplacementReview], error) {
		return discoveryCall[contract.PackReplacementReview](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "pack", "replacement"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("replace-season-pack", "PUT", "monitors/{id}/pack/replacement", "Replace a failed pack or authorize a single replacement if the active torrent stalls"), func(ctx context.Context, i *ReplacePackInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "pack", "replacement"), "PUT", i.Authorization, contract.PackReplacementWrite{PackReplacement: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("get-pack-options", "GET", "monitors/{id}/pack", "List unmonitored aired episodes for an imported season pack"), func(ctx context.Context, i *PackOptionsInput) (*connectionOutput[contract.PackOptions], error) {
		target := monitors.JoinPath(i.ID, "pack")
		if i.Season != 0 {
			target.RawQuery = "season=" + strconv.Itoa(i.Season)
		}
		return discoveryCall[contract.PackOptions](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("extend-season-pack", "PUT", "monitors/{id}/pack", "Check additional episodes against the original season transfer without submitting a download"), func(ctx context.Context, i *ExtendPackInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "pack"), "PUT", i.Authorization, contract.PackWrite{PackSelection: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("get-monitor-streams", "GET", "monitors/{id}/streams", "Read video, audio and subtitle details from a monitored library video"), func(ctx context.Context, i *VersionsInput) (*connectionOutput[contract.ImportStreams], error) {
		return discoveryCall[contract.ImportStreams](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "streams"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("get-monitor-versions", "GET", "monitors/{id}/versions", "Inspect a local upgrade candidate or verified previous versions"), func(ctx context.Context, i *VersionsInput) (*connectionOutput[contract.FileVersions], error) {
		return discoveryCall[contract.FileVersions](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "versions"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("change-monitor-version", "PUT", "monitors/{id}/versions", "Authorize upgrades, prepare, switch or recover versions, or manage individual backups in Trash"), func(ctx context.Context, i *ChangeVersionInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "versions"), "PUT", i.Authorization, contract.VersionWrite{VersionAction: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("get-monitor-folder", "GET", "monitors/{id}/folder", "Review a missing monitored movie or season folder"), func(ctx context.Context, i *VersionsInput) (*connectionOutput[contract.MonitorFolder], error) {
		return discoveryCall[contract.MonitorFolder](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "folder"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("repair-monitor-folder", "PUT", "monitors/{id}/folder", "Prepare a reviewed folder for all affected monitors without starting transfers"), func(ctx context.Context, i *MonitorFolderInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "folder"), "PUT", i.Authorization, contract.MovieFolderWrite{MovieFolderApproval: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("edit-monitor-rule", "PUT", "monitors/{id}/rule", "Change one monitor's search rule while preserving paused and blocked states"), func(ctx context.Context, i *MonitorEditInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID, "rule"), "PUT", i.Authorization, contract.MonitorRuleWrite{MonitorRuleInput: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("change-monitor", "PUT", "monitors/{id}", "Manage a monitor, search now, or stop following a season or series"), func(ctx context.Context, i *MonitorChangeInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, monitors.JoinPath(i.ID), "PUT", i.Authorization, contract.MonitorWrite{MonitorAction: i.Body, Revision: rev}, true)
	})
}
