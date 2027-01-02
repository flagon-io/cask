package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type EncoderInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.EncoderChoice
}
type ConversionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.ConversionControl
}
type CleanupInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.RetentionWrite
}
type ReserveInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.Reserve
}
type StartSearchInput struct {
	FulfillmentRequestInput
	Body contract.StartSearch
}
type SeriesAutomationInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.SeriesAutomationConfig
}
type AutomationWriteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.MovieAutomationConfig
}
type AutomationPreviewInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.MoviePreviewInput
}
type ReleaseSearchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-f0-9]{32}$"`
	Quality       string `query:"quality" enum:"480p,576p,720p,1080p,2160p" default:"1080p"`
}
type MovieFolderInput struct {
	FulfillmentRequestInput
	Body contract.MovieFolderApproval
}
type MovieImportInput struct {
	FulfillmentRequestInput
	Body contract.ImportConfig
}
type DownloadInput struct {
	FulfillmentRequestInput
	Body acquisition.MovieSelection
}
type FulfillmentRouteKindInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `path:"kind" enum:"movie,series"`
}
type FulfillmentRouteInput struct {
	FulfillmentRouteKindInput
	IfMatch string `header:"If-Match" required:"false"`
	Body    contract.FulfillmentRouteConfig
}
type LibraryStopInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
}
type FollowTorrentInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid"`
	IfMatch       string `header:"If-Match" required:"false"`
}
type RestoreMoviePartInput struct {
	FollowTorrentInput
	Body contract.MoviePartChoice
}
type ChooseTorrentVideoInput struct {
	FollowTorrentInput
	Body contract.TorrentVideoChoice
}
type watchRequestInput struct {
	FulfillmentRequestInput
	Season  string `query:"season" required:"false" pattern:"^(0|[1-9][0-9]{0,2})$" doc:"Season, including zero for specials. Supply with episode."`
	Episode string `query:"episode" required:"false" pattern:"^[1-9][0-9]{0,3}$" doc:"Exact episode within this requested series or season."`
}
type FulfillmentRequestInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-f0-9]{32}$"`
	IfMatch       string `header:"If-Match" required:"false"`
}
type routeOutput struct {
	CacheControl string `header:"Cache-Control"`
	ETag         string `header:"ETag"`
	Body         contract.FulfillmentRoute
}

func fulfillmentRevision(value string) (int, error) {
	if value == "" {
		return 0, huma.Error428PreconditionRequired("Use If-Match: \"rev-N\" (rev-0 for a new route or job)")
	}
	if !strings.HasPrefix(value, `"rev-`) || !strings.HasSuffix(value, `"`) {
		return 0, huma.Error400BadRequest("Invalid If-Match validator")
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(value, `"rev-`), `"`))
	if err != nil || n < 0 {
		return 0, huma.Error400BadRequest("Invalid If-Match validator")
	}
	return n, nil
}
func routeResult(v *connectionOutput[contract.FulfillmentRoute], err error) (*routeOutput, error) {
	if err != nil {
		return nil, err
	}
	return &routeOutput{CacheControl: "no-store", ETag: `"rev-` + strconv.Itoa(v.Body.Revision) + `"`, Body: v.Body}, nil
}
func registerFulfillment(hapi huma.API, cfg Config, discoveryBase, catalogBase *url.URL, verifier *auth.Verifier, client *http.Client) {
	registerProfiles(hapi, cfg, discoveryBase, verifier, client)
	op := func(id, method, path, summary string) huma.Operation {
		limit := int64(8192)
		if id == "save-series-automation" || id == "save-movie-automation" || id == "preview-movie-automation" {
			limit = 65536
		}
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fulfillment"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 412, 422, 428, 503}, MaxBodyBytes: limit}
	}
	registerStreams(hapi, cfg, verifier, client, discoveryBase, op)
	conversions := discoveryBase.JoinPath("v1", "conversions")
	huma.Register(hapi, op("stop-conversion", "PUT", "/api/v1/conversions/{id}/stop", "Stop one pending or running movie conversion and preserve the transfer"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.ConversionQueue], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.ConversionQueue](ctx, cfg, verifier, client, conversions.JoinPath(i.ID, "stop"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: rev}, true)
	})
	huma.Register(hapi, op("stop-library-conversion", "PUT", "/api/v1/conversions/library/{id}/stop", "Stop a compatible copy before publication"), func(ctx context.Context, i *LibraryStopInput) (*connectionOutput[contract.ConversionQueue], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.ConversionQueue](ctx, cfg, verifier, client, conversions.JoinPath("library", i.ID, "stop"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: rev}, true)
	})
	huma.Register(hapi, op("set-conversion-encoder", "PUT", "/api/v1/conversions/encoder", "Test and select a video encoder for future conversion starts"), func(ctx context.Context, i *EncoderInput) (*connectionOutput[contract.ConversionQueue], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.ConversionQueue](ctx, cfg, verifier, client, conversions.JoinPath("encoder"), "PUT", i.Authorization, contract.EncoderWrite{EncoderChoice: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("get-conversions", "GET", "/api/v1/conversions", "Review request and library conversions"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.ConversionQueue], error) {
		return discoveryCall[contract.ConversionQueue](ctx, cfg, verifier, client, conversions, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("set-conversions", "PUT", "/api/v1/conversions", "Pause or resume queued conversions"), func(ctx context.Context, i *ConversionInput) (*connectionOutput[contract.ConversionQueue], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.ConversionQueue](ctx, cfg, verifier, client, conversions, "PUT", i.Authorization, contract.ConversionSettings{ConversionControl: i.Body, Revision: rev}, true)
	})
	cleanup := discoveryBase.JoinPath("v1", "storage", "retention")
	huma.Register(hapi, op("get-library-retention", "GET", "/api/v1/storage/retention", "Review disk usage, scheduled removals and protected imports"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.RetentionReport], error) {
		return discoveryCall[contract.RetentionReport](ctx, cfg, verifier, client, cleanup, "GET", i.Authorization, nil, true)
	})
	for _, method := range []string{"POST", "PUT"} {
		action := "preview"
		if method == "PUT" {
			action = "save"
		}
		huma.Register(hapi, op(action+"-library-retention", method, "/api/v1/storage/retention", action+" library cleanup rules"), func(ctx context.Context, i *CleanupInput) (*connectionOutput[contract.RetentionReport], error) {
			return discoveryCall[contract.RetentionReport](ctx, cfg, verifier, client, cleanup, method, i.Authorization, i.Body, true)
		})
	}
	reserve := discoveryBase.JoinPath("v1", "storage", "reserve")
	huma.Register(hapi, op("storage-reserve", "GET", "/api/v1/storage/reserve", "Get the configured free space reserve"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.ReserveSettings], error) {
		return discoveryCall[contract.ReserveSettings](ctx, cfg, verifier, client, reserve, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("set-storage-reserve", "PUT", "/api/v1/storage/reserve", "Set the minimum free space for managed downloads and library imports"), func(ctx context.Context, i *ReserveInput) (*connectionOutput[contract.ReserveSettings], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.ReserveSettings](ctx, cfg, verifier, client, reserve, "PUT", i.Authorization, contract.ReserveSettings{Reserve: i.Body, Revision: rev}, true)
	})
	huma.Register(hapi, op("check-storage", "POST", "/api/v1/storage/check", "Check import roots, free space, hardlinks and atomic swaps with temporary files"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.StorageCheck], error) {
		return discoveryCall[contract.StorageCheck](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "storage", "check"), "POST", i.Authorization, nil, true)
	})
	seriesAutomation := discoveryBase.JoinPath("v1", "series-automation")
	huma.Register(hapi, op("get-series-automation", "GET", "/api/v1/series-automation", "Get the subscription rule for approved series and season requests"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.SeriesAutomation], error) {
		return discoveryCall[contract.SeriesAutomation](ctx, cfg, verifier, client, seriesAutomation, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("save-series-automation", "PUT", "/api/v1/series-automation", "Set the subscription rule for future series and season approvals"), func(ctx context.Context, i *SeriesAutomationInput) (*connectionOutput[contract.SeriesAutomation], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.SeriesAutomation](ctx, cfg, verifier, client, seriesAutomation, "PUT", i.Authorization, contract.SeriesAutomation{SeriesAutomationConfig: i.Body, Revision: revision}, true)
	})
	automation := discoveryBase.JoinPath("v1", "movie-automation")
	huma.Register(hapi, op("get-movie-automation", "GET", "/api/v1/movie-automation", "Get automatic movie download settings and eligible connections"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.MovieAutomationSettings], error) {
		return discoveryCall[contract.MovieAutomationSettings](ctx, cfg, verifier, client, automation, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("save-movie-automation", "PUT", "/api/v1/movie-automation", "Set a download rule for future movie approvals"), func(ctx context.Context, i *AutomationWriteInput) (*connectionOutput[contract.MovieAutomation], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MovieAutomation](ctx, cfg, verifier, client, automation, "PUT", i.Authorization, contract.MovieAutomationWrite{MovieAutomationConfig: i.Body, Revision: revision}, true)
	})
	huma.Register(hapi, op("preview-movie-automation", "POST", "/api/v1/movie-automation/preview", "Rank releases for one movie without queuing a transfer"), func(ctx context.Context, i *AutomationPreviewInput) (*connectionOutput[contract.MoviePreview], error) {
		return discoveryCall[contract.MoviePreview](ctx, cfg, verifier, sourceReadClient(client), automation.JoinPath("preview"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("start-movie-search", "PUT", "/api/v1/requests/{id}/start-search", "Apply the current movie rule or recheck a pending regional release"), func(ctx context.Context, i *StartSearchInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "start-search"), "PUT", i.Authorization, contract.StartSearchWrite{StartSearch: i.Body, Revision: revision}, true)
	})
	for _, method := range []string{"GET", "PUT"} {
		operation := op("watch-movie-request", method, "/api/v1/requests/{id}/watch", "Follow a movie or requested episode until it is playable")
		if method == "PUT" {
			operation.OperationID = "follow-request-playback"
			operation.Summary = "Follow playback and prioritize an eligible search for 15 seconds"
			operation.DefaultStatus = 200
		}
		huma.Register(hapi, operation, func(ctx context.Context, i *watchRequestInput) (*connectionOutput[contract.MovieWatch], error) {
			p, err := verifier.Verify(ctx, i.Authorization)
			if err != nil {
				return nil, huma.Error401Unauthorized("Sign in to watch")
			}
			if !cfg.canPlay(p) {
				return nil, huma.Error403Forbidden("Playback access required")
			}
			h := http.Header{}
			h.Set("X-Cask-Subject", p.Subject)
			h.Set("X-Cask-Admin", strconv.FormatBool(cfg.isAdmin(p)))
			h.Set("X-Cask-Catalog-Access", "true")
			target := discoveryBase.JoinPath("v1", "requests", i.ID, "watch")
			if (i.Season == "") != (i.Episode == "") {
				return nil, huma.Error400BadRequest("Select a season and episode")
			}
			if i.Episode != "" {
				target.RawQuery = url.Values{"season": {i.Season}, "episode": {i.Episode}}.Encode()
			}
			return requestService[contract.MovieWatch](ctx, client, cfg, target, method, nil, h, "Discovery")
		})
	}
	huma.Register(hapi, op("get-request-file", "GET", "/api/v1/requests/{id}/file", "Verify an imported movie and its original download"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.RequestFile], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return discoveryCall[contract.RequestFile](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "file"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("restore-request-file", "PUT", "/api/v1/requests/{id}/restore-file", "Restore a missing movie with the recorded import settings"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "restore-file"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
	huma.Register(hapi, op("repair-request-folder", "PUT", "/api/v1/requests/{id}/repair-folder", "Recreate or accept the reviewed empty movie folder without importing"), func(ctx context.Context, i *MovieFolderInput) (*connectionOutput[contract.RequestFile], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.RequestFile](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "repair-folder"), "PUT", i.Authorization, contract.MovieFolderWrite{Revision: revision, MovieFolderApproval: i.Body}, true)
	})
	huma.Register(hapi, op("approve-request-extension", "PUT", "/api/v1/requests/{id}/approve-extension", "Approve the verified replacement extension for one movie transfer"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "approve-extension"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
	huma.Register(hapi, op("review-torrent-videos", "GET", "/api/v1/fulfillments/{id}/videos", "Review completed videos on the original torrent"), func(ctx context.Context, i *FollowTorrentInput) (*connectionOutput[contract.TorrentVideoReview], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		target := discoveryBase.JoinPath("v1", "fulfillments", i.ID, "videos")
		target.RawQuery = "revision=" + strconv.Itoa(revision)
		return discoveryCall[contract.TorrentVideoReview](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("choose-torrent-video", "PUT", "/api/v1/fulfillments/{id}/videos", "Retry the import with a reviewed torrent video"), func(ctx context.Context, i *ChooseTorrentVideoInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillments", i.ID, "videos"), "PUT", i.Authorization, contract.TorrentVideoWrite{Revision: revision, TorrentVideoChoice: i.Body}, true)
	})
	huma.Register(hapi, op("review-movie-parts", "GET", "/api/v1/fulfillments/{id}/movie-parts", "Check library and original torrent files for a split movie"), func(ctx context.Context, i *FollowTorrentInput) (*connectionOutput[contract.MoviePartReview], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		target := discoveryBase.JoinPath("v1", "fulfillments", i.ID, "movie-parts")
		target.RawQuery = "revision=" + strconv.Itoa(revision)
		return discoveryCall[contract.MoviePartReview](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("restore-movie-part", "PUT", "/api/v1/fulfillments/{id}/movie-parts", "Restore selected missing discs from the original torrent"), func(ctx context.Context, i *RestoreMoviePartInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillments", i.ID, "movie-parts"), "PUT", i.Authorization, contract.MoviePartWrite{Revision: revision, MoviePartChoice: i.Body}, true)
	})
	huma.Register(hapi, op("follow-torrent", "PUT", "/api/v1/fulfillments/{id}/follow-torrent", "Verify and follow an unconfirmed torrent without submitting another download"), func(ctx context.Context, i *FollowTorrentInput) (*connectionOutput[contract.MonitorResult], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.MonitorResult](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillments", i.ID, "follow-torrent"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
	huma.Register(hapi, op("check-request-transfer", "PUT", "/api/v1/requests/{id}/check-transfer", "Recheck a confirmed download after a failed status lookup"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "check-transfer"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
	huma.Register(hapi, op("stop-movie-search", "PUT", "/api/v1/requests/{id}/stop-search", "Stop one automatic release search and keep the approval"), func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "stop-search"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
	huma.Register(hapi, op("get-delegation-options", "GET", "/api/v1/catalog/connections/{id}/delegation-options", "List actual quality profiles and accessible root folders from a saved manager"), func(ctx context.Context, i *ConnectionDeleteInput) (*connectionOutput[catalog.DelegationOptions], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[catalog.DelegationOptions](ctx, client, cfg, catalogBase.JoinPath("v1", "delegation-options", i.ID), "GET", nil)
	})
	huma.Register(hapi, op("list-fulfillment-routes", "GET", "/api/v1/fulfillment-routes", "List opt-in request delegation routes"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.FulfillmentRoutes], error) {
		return discoveryCall[contract.FulfillmentRoutes](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillment-routes"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("get-fulfillment-route", "GET", "/api/v1/fulfillment-routes/{kind}", "Get a delegation route and revision"), func(ctx context.Context, i *FulfillmentRouteKindInput) (*routeOutput, error) {
		return routeResult(discoveryCall[contract.FulfillmentRoute](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillment-routes", i.Kind), "GET", i.Authorization, nil, true))
	})
	huma.Register(hapi, op("put-fulfillment-route", "PUT", "/api/v1/fulfillment-routes/{kind}", "Conditionally enable or disable delegation for future approvals"), func(ctx context.Context, i *FulfillmentRouteInput) (*routeOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return routeResult(discoveryCall[contract.FulfillmentRoute](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "fulfillment-routes", i.Kind), "PUT", i.Authorization, contract.FulfillmentRouteWrite{FulfillmentRouteConfig: i.Body, Revision: revision}, true))
	})
	huma.Register(hapi, op("list-movie-releases", "GET", "/api/v1/requests/{id}/releases", "Find matching magnet releases for an approved movie"), func(ctx context.Context, i *ReleaseSearchInput) (*connectionOutput[acquisition.MovieOptions], error) {
		target := discoveryBase.JoinPath("v1", "requests", i.ID, "releases")
		target.RawQuery = "quality=" + url.QueryEscape(i.Quality)
		return discoveryCall[acquisition.MovieOptions](ctx, cfg, verifier, sourceReadClient(client), target, "GET", i.Authorization, nil, true)
	})
	importOp := op("queue-movie-import", "PUT", "/api/v1/requests/{id}/import", "Copy or transcode a Cask movie download after it finishes")
	importOp.DefaultStatus = 202
	huma.Register(hapi, importOp, func(ctx context.Context, i *MovieImportInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "import"), "PUT", i.Authorization, contract.ImportAction{ImportConfig: i.Body, Revision: revision}, true)
	})
	download := op("queue-movie-download", "PUT", "/api/v1/requests/{id}/download", "Queue an explicit create-only movie download")
	download.DefaultStatus = 202
	huma.Register(hapi, download, func(ctx context.Context, i *DownloadInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "download"), "PUT", i.Authorization, acquisition.MovieWrite{MovieSelection: i.Body, Revision: revision}, true)
	})
	replacement := op("queue-movie-replacement", "PUT", "/api/v1/requests/{id}/replacement", "Download and import a missing movie with its saved settings")
	replacement.DefaultStatus = 202
	huma.Register(hapi, replacement, func(ctx context.Context, i *DownloadInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "replacement"), "PUT", i.Authorization, acquisition.MovieWrite{MovieSelection: i.Body, Revision: revision}, true)
	})
	action := op("queue-request-fulfillment", "PUT", "/api/v1/requests/{id}/fulfillment", "Queue an approved request or safely retry/reconcile its fulfillment")
	action.DefaultStatus = 202
	huma.Register(hapi, action, func(ctx context.Context, i *FulfillmentRequestInput) (*connectionOutput[contract.Request], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, discoveryBase.JoinPath("v1", "requests", i.ID, "fulfillment"), "PUT", i.Authorization, contract.FulfillmentAction{Revision: revision}, true)
	})
}
