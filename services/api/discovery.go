package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type LocalMatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          catalog.LocalMatchBatch
}
type DiscoverySearchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" enum:"movie,series,all" default:"movie" doc:"All searches movies and series together by title"`
	Release       string `query:"release" enum:"released,upcoming,all" default:"all" doc:"Released requires a known premiere on or before today UTC. All includes undated titles."`
	Year          int    `query:"year" minimum:"0" maximum:"9999" doc:"Premiere year, zero for any"`
	Genre         int    `query:"genre" minimum:"0" maximum:"2147483647" doc:"TMDB genre ID"`
	Rating        int    `query:"min_rating" minimum:"0" maximum:"10" doc:"Minimum TMDB rating. Title search filters each provider page."`
	Sort          string `query:"sort" enum:"popular,newest,rating" default:"popular" doc:"Browse order. Title searches use relevance."`
	Query         string `query:"query" maxLength:"200"`
	Page          int    `query:"page" minimum:"1" maximum:"500" default:"1"`
	Region        string `query:"region" maxLength:"2"`
	Provider      int    `query:"provider_id" minimum:"0" maximum:"2147483647" default:"0" doc:"Filter subscription streaming catalog; cannot combine with title search"`
}
type WatchProvidersInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" enum:"movie,series" default:"movie"`
	Region        string `query:"region" pattern:"^[A-Z]{2}$" default:"US"`
}
type AccountWatchlistInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Offset        int    `query:"offset" minimum:"0" maximum:"2000" default:"0"`
}
type AccountWatchlistWrite struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.AccountWatchlistChange
}
type WatchlistInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.WatchlistChange
}
type ListSourceInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.ListSource
}
type WatchlistImportInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.WatchlistImport
}
type WatchlistFollowInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.WatchlistFollow
}
type TrendingInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Window        string `query:"window" enum:"day,week" default:"day"`
}
type SavedSearchesInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.SavedSearches
}
type DiscoverySettingsInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.SettingsInput
}
type SeasonRequestsInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.SeasonBatchInput
}
type MediaRequestInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.RequestInput
}
type MediaRequestListInput struct {
	NeedsReply    bool   `query:"needs_reply" doc:"Show discussions awaiting your reply, oldest message first."`
	OpenIssues    bool   `query:"open_issues" doc:"Only requests with an unresolved report."`
	Cursor        string `query:"cursor" maxLength:"8192" doc:"Opaque cursor from Link. Omit offset."`
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Offset        int    `query:"offset" minimum:"0" maximum:"5000" default:"0"`
	Limit         int    `query:"limit" minimum:"1" maximum:"100" default:"25"`
	Status        string `query:"status" enum:"pending,approved,declined,cancelled"`
}
type ConversationInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-f0-9]{32}$"`
}
type ConversationWriteInput struct {
	ConversationInput
	Body contract.ConversationWrite
}
type RequestEpisodesInput struct {
	ConversationInput
	Query  string `query:"query" maxLength:"120" doc:"Filter by episode code, name or current status."`
	Cursor string `query:"cursor" maxLength:"8192"`
	Limit  int    `query:"limit" minimum:"1" maximum:"25" default:"10"`
}
type MediaDecisionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-f0-9]{32}$"`
	Body          contract.Decision
}

func discoveryCall[T any](ctx context.Context, cfg Config, verifier *auth.Verifier, client *http.Client, target *url.URL, method, authorization string, body any, admin bool) (*connectionOutput[T], error) {
	principal, err := verifier.Verify(ctx, authorization)
	if err != nil {
		return nil, huma.Error401Unauthorized("Valid bearer token required")
	}
	isAdmin := cfg.isAdmin(principal)
	if admin && !isAdmin {
		return nil, huma.Error403Forbidden("Cask administrator access required")
	}
	// Construct these trusted headers from the verified JWT, never from public request headers.
	h := http.Header{}
	h.Set("X-Cask-Subject", principal.Subject)
	h.Set("X-Cask-Admin", strconv.FormatBool(isAdmin))
	h.Set("X-Cask-Catalog-Access", strconv.FormatBool(cfg.canView(principal)))
	return requestService[T](ctx, client, cfg, target, method, body, h, "Discovery")
}

type PersonDetailInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
}
type PersonTitlesInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
	Page          int    `query:"page" minimum:"1" maximum:"500" default:"1"`
}
type RelatedInput struct {
	MediaDetailInput
	List string `query:"list" enum:"recommendations,similar" default:"recommendations"`
	Page int    `query:"page" minimum:"1" maximum:"500" default:"1"`
}
type RegionalMediaInput struct {
	MediaDetailInput
	Region string `query:"region" pattern:"^[A-Z]{2}$" doc:"Include movie release dates in this region."`
}
type MediaDetailInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `path:"kind" enum:"movie,series"`
	ID            int    `path:"id" minimum:"1" maximum:"2147483647"`
}
type BlockChangeInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.BlockChange
}
type RequestPolicyInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.RequestPolicy
}

// Large public lists require several rounds of provider reads. Keep the
// longer deadline scoped to calls that fetch the source before committing.
func movieSourceClient(client *http.Client) *http.Client {
	return &http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect, Timeout: 48 * time.Second}
}

func registerDiscovery(hapi huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	registerMonitors(hapi, cfg, base, verifier, client)
	registerMembers(hapi, cfg, base, verifier, client)
	op := func(id, method, path, summary, tag string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{tag}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 503}, MaxBodyBytes: 65536}
	}
	matches := op("match-local-library", "PUT", "/api/v1/catalog/matches", "Verify and atomically match, refresh or unlink up to twelve reviewed local titles", "Catalog")
	matches.Errors = append(matches.Errors, 412, 422)
	huma.Register(hapi, matches, func(ctx context.Context, i *LocalMatchInput) (*connectionOutput[catalog.MatchResult], error) {
		return discoveryCall[catalog.MatchResult](ctx, cfg, verifier, client, base.JoinPath("v1", "library", "matches"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("get-request-blocklist", "GET", "/api/v1/requests/blocklist", "List titles blocked for household requests", "Requests"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.RequestBlocklist], error) {
		return discoveryCall[contract.RequestBlocklist](ctx, cfg, verifier, client, base.JoinPath("v1", "request-blocklist"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("update-request-blocklist", "PUT", "/api/v1/requests/blocklist", "Block or unblock a title for requests", "Requests"), func(ctx context.Context, i *BlockChangeInput) (*connectionOutput[contract.RequestBlocklist], error) {
		return discoveryCall[contract.RequestBlocklist](ctx, cfg, verifier, client, base.JoinPath("v1", "request-blocklist"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("get-request-policy", "GET", "/api/v1/requests/policy", "Read administrator request permissions", "Requests"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.RequestPolicy], error) {
		return discoveryCall[contract.RequestPolicy](ctx, cfg, verifier, client, base.JoinPath("v1", "request-policy"), "GET", i.Authorization, nil, true)
	})
	huma.Register(hapi, op("update-request-policy", "PUT", "/api/v1/requests/policy", "Configure default and per-account request permissions", "Requests"), func(ctx context.Context, i *RequestPolicyInput) (*connectionOutput[contract.RequestPolicy], error) {
		return discoveryCall[contract.RequestPolicy](ctx, cfg, verifier, client, base.JoinPath("v1", "request-policy"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("get-discovery-settings", "GET", "/api/v1/discovery/settings", "Check metadata provider configuration", "Discovery"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.Settings], error) {
		return discoveryCall[contract.Settings](ctx, cfg, verifier, client, base.JoinPath("v1", "settings"), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("update-discovery-settings", "PUT", "/api/v1/discovery/settings", "Test and save or clear the TMDB access token", "Discovery"), func(ctx context.Context, i *DiscoverySettingsInput) (*connectionOutput[contract.Settings], error) {
		return discoveryCall[contract.Settings](ctx, cfg, verifier, client, base.JoinPath("v1", "settings"), "PUT", i.Authorization, i.Body, true)
	})
	huma.Register(hapi, op("list-watch-providers", "GET", "/api/v1/discovery/watch-providers", "List streaming providers in a selected region", "Discovery"), func(ctx context.Context, i *WatchProvidersInput) (*connectionOutput[contract.WatchProviders], error) {
		target := base.JoinPath("v1", "watch-providers")
		target.RawQuery = url.Values{"kind": {i.Kind}, "region": {i.Region}}.Encode()
		return discoveryCall[contract.WatchProviders](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false)
	})
	watchlist := base.JoinPath("v1", "watchlist")
	account := watchlist.JoinPath("account")
	const accountPath = "/api/v1/discovery/watchlist/account"
	huma.Register(hapi, op("start-watchlist-approval", "POST", accountPath+"/approval", "Start a private TMDB watchlist connection", "Discovery"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.WatchlistApproval], error) {
		return discoveryCall[contract.WatchlistApproval](ctx, cfg, verifier, client, account.JoinPath("approval"), "POST", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("get-account-watchlist", "GET", accountPath, "Browse your private TMDB watchlist", "Discovery"), func(ctx context.Context, i *AccountWatchlistInput) (*connectionOutput[contract.AccountWatchlist], error) {
		target := *account
		target.RawQuery = "offset=" + strconv.Itoa(i.Offset)
		return discoveryCall[contract.AccountWatchlist](ctx, cfg, verifier, client, &target, "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("change-account-watchlist", "PUT", accountPath, "Connect, refresh or disconnect your private TMDB watchlist", "Discovery"), func(ctx context.Context, i *AccountWatchlistWrite) (*connectionOutput[contract.AccountWatchlist], error) {
		return discoveryCall[contract.AccountWatchlist](ctx, cfg, verifier, client, account, "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("get-watchlist", "GET", "/api/v1/discovery/watchlist", "Get your private watchlist", "Discovery"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.Watchlist], error) {
		return discoveryCall[contract.Watchlist](ctx, cfg, verifier, client, watchlist, "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("update-watchlist", "PUT", "/api/v1/discovery/watchlist", "Save or remove one watchlist title", "Discovery"), func(ctx context.Context, i *WatchlistInput) (*connectionOutput[contract.Watchlist], error) {
		return discoveryCall[contract.Watchlist](ctx, cfg, verifier, client, watchlist, "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("follow-watchlist", "PUT", "/api/v1/discovery/watchlist/follow", "Follow future TMDB list additions daily or use zero to stop", "Discovery"), func(ctx context.Context, i *WatchlistFollowInput) (*connectionOutput[contract.Watchlist], error) {
		return discoveryCall[contract.Watchlist](ctx, cfg, verifier, movieSourceClient(client), watchlist.JoinPath("follow"), "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("import-watchlist", "PUT", "/api/v1/discovery/watchlist/import", "Add selected list titles to your watchlist", "Discovery"), func(ctx context.Context, i *WatchlistImportInput) (*connectionOutput[contract.Watchlist], error) {
		return discoveryCall[contract.Watchlist](ctx, cfg, verifier, movieSourceClient(client), watchlist.JoinPath("import"), "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("preview-watchlist", "POST", "/api/v1/discovery/watchlist/preview", "Preview a public TMDB list", "Discovery"), func(ctx context.Context, i *ListSourceInput) (*connectionOutput[contract.ListPreview], error) {
		return discoveryCall[contract.ListPreview](ctx, cfg, verifier, movieSourceClient(client), watchlist.JoinPath("preview"), "POST", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("trending", "GET", "/api/v1/discovery/trending", "Get movies and series trending today or this week", "Discovery"), func(ctx context.Context, i *TrendingInput) (*connectionOutput[contract.SearchResult], error) {
		target := base.JoinPath("v1", "trending")
		target.RawQuery = url.Values{"window": {i.Window}}.Encode()
		return discoveryCall[contract.SearchResult](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false)
	})
	saved := base.JoinPath("v1", "saved-searches")
	huma.Register(hapi, op("get-saved-searches", "GET", "/api/v1/discovery/saved-searches", "List your personal searches and shelves", "Discovery"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.SavedSearches], error) {
		return discoveryCall[contract.SavedSearches](ctx, cfg, verifier, client, saved, "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("save-searches", "PUT", "/api/v1/discovery/saved-searches", "Replace your personal searches at the reviewed revision", "Discovery"), func(ctx context.Context, i *SavedSearchesInput) (*connectionOutput[contract.SavedSearches], error) {
		return discoveryCall[contract.SavedSearches](ctx, cfg, verifier, client, saved, "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("search-discovery", "GET", "/api/v1/discovery/search", "Search or browse popular movies and series", "Discovery"), func(ctx context.Context, i *DiscoverySearchInput) (*pageOutput[contract.SearchResult], error) {
		target := base.JoinPath("v1", "search")
		q := target.Query()
		q.Set("kind", i.Kind)
		q.Set("query", i.Query)
		q.Set("page", strconv.Itoa(i.Page))
		q.Set("region", i.Region)
		q.Set("provider_id", strconv.Itoa(i.Provider))
		q.Set("release", i.Release)
		q.Set("year", strconv.Itoa(i.Year))
		q.Set("genre", strconv.Itoa(i.Genre))
		q.Set("min_rating", strconv.Itoa(i.Rating))
		q.Set("sort", i.Sort)
		target.RawQuery = q.Encode()
		out, err := paged(discoveryCall[contract.SearchResult](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false))
		if err != nil {
			return nil, err
		}
		out.Link = providerLinks("/api/v1/discovery/search", q, "page", 1, i.Page, 1, 500, i.Page < out.Body.TotalPages)
		return out, nil
	})
	huma.Register(hapi, op("list-title-trailers", "GET", "/api/v1/discovery/media/{kind}/{id}/trailers", "Find official movie or series trailers and teasers", "Discovery"), func(ctx context.Context, i *MediaDetailInput) (*connectionOutput[contract.TitleTrailers], error) {
		return discoveryCall[contract.TitleTrailers](ctx, cfg, verifier, client, base.JoinPath("v1", "media", i.Kind, strconv.Itoa(i.ID), "trailers"), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("get-person-details", "GET", "/api/v1/discovery/people/{id}", "Read a contributor biography", "Discovery"), func(ctx context.Context, i *PersonDetailInput) (*connectionOutput[contract.PersonDetails], error) {
		return discoveryCall[contract.PersonDetails](ctx, cfg, verifier, client, base.JoinPath("v1", "people", strconv.Itoa(i.ID)), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("get-title-credits", "GET", "/api/v1/discovery/media/{kind}/{id}/credits", "Browse cast and crew for a movie or series", "Discovery"), func(ctx context.Context, i *MediaDetailInput) (*connectionOutput[contract.TitleCredits], error) {
		return discoveryCall[contract.TitleCredits](ctx, cfg, verifier, client, base.JoinPath("v1", "media", i.Kind, strconv.Itoa(i.ID), "credits"), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("list-person-titles", "GET", "/api/v1/discovery/people/{id}/titles", "Browse movies and series credited to a person by popularity", "Discovery"), func(ctx context.Context, i *PersonTitlesInput) (*pageOutput[contract.SearchResult], error) {
		path := "people/" + strconv.Itoa(i.ID) + "/titles"
		target := base.JoinPath("v1", path)
		q := target.Query()
		q.Set("page", strconv.Itoa(i.Page))
		target.RawQuery = q.Encode()
		out, err := paged(discoveryCall[contract.SearchResult](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false))
		if err != nil {
			return nil, err
		}
		out.Link = providerLinks("/api/v1/discovery/"+path, q, "page", 1, i.Page, 1, 500, i.Page < out.Body.TotalPages)
		return out, nil
	})
	huma.Register(hapi, op("list-related-media", "GET", "/api/v1/discovery/media/{kind}/{id}/related", "Browse recommendations or similar titles", "Discovery"), func(ctx context.Context, i *RelatedInput) (*pageOutput[contract.SearchResult], error) {
		path := "media/" + i.Kind + "/" + strconv.Itoa(i.ID) + "/related"
		target := base.JoinPath("v1", path)
		q := target.Query()
		q.Set("list", i.List)
		q.Set("page", strconv.Itoa(i.Page))
		target.RawQuery = q.Encode()
		out, err := paged(discoveryCall[contract.SearchResult](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false))
		if err != nil {
			return nil, err
		}
		out.Link = providerLinks("/api/v1/discovery/"+path, q, "page", 1, i.Page, 1, 500, i.Page < out.Body.TotalPages)
		return out, nil
	})
	huma.Register(hapi, op("get-discovery-media", "GET", "/api/v1/discovery/media/{kind}/{id}", "Get canonical movie or series details and availability", "Discovery"), func(ctx context.Context, i *RegionalMediaInput) (*connectionOutput[contract.Media], error) {
		target := base.JoinPath("v1", "media", i.Kind, strconv.Itoa(i.ID))
		if i.Region != "" {
			target.RawQuery = url.Values{"region": {i.Region}}.Encode()
		}
		return discoveryCall[contract.Media](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("list-request-episodes", "GET", "/api/v1/requests/{id}/episodes", "List tracked episodes and recent changes for an approved series request", "Requests"), func(ctx context.Context, i *RequestEpisodesInput) (*pageOutput[contract.RequestEpisodePage], error) {
		target := base.JoinPath("v1", "requests", i.ID, "episodes")
		q := url.Values{"query": {i.Query}, "limit": {strconv.Itoa(i.Limit)}}
		if i.Cursor != "" {
			q.Set("cursor", i.Cursor)
		}
		target.RawQuery = q.Encode()
		return paged(discoveryCall[contract.RequestEpisodePage](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false))
	})
	huma.Register(hapi, op("get-request-conversation", "GET", "/api/v1/requests/{id}/conversation", "Read a private request conversation", "Requests"), func(ctx context.Context, i *ConversationInput) (*connectionOutput[contract.RequestConversation], error) {
		return discoveryCall[contract.RequestConversation](ctx, cfg, verifier, client, base.JoinPath("v1", "requests", i.ID, "conversation"), "GET", i.Authorization, nil, false)
	})
	huma.Register(hapi, op("update-request-conversation", "PUT", "/api/v1/requests/{id}/conversation", "Comment on a request, report a problem or resolve it", "Requests"), func(ctx context.Context, i *ConversationWriteInput) (*connectionOutput[contract.RequestConversation], error) {
		return discoveryCall[contract.RequestConversation](ctx, cfg, verifier, client, base.JoinPath("v1", "requests", i.ID, "conversation"), "PUT", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("list-media-requests", "GET", "/api/v1/requests", "List own requests, or all requests as administrator", "Requests"), func(ctx context.Context, i *MediaRequestListInput) (*pageOutput[contract.RequestList], error) {
		target := base.JoinPath("v1", "requests")
		q := target.Query()
		if i.Cursor != "" {
			if i.Offset != 0 {
				return nil, huma.Error422UnprocessableEntity("Choose either cursor or offset")
			}
			q.Set("cursor", i.Cursor)
		} else if i.Offset > 0 {
			q.Set("offset", strconv.Itoa(i.Offset))
		}
		q.Set("limit", strconv.Itoa(i.Limit))
		q.Set("status", i.Status)
		if i.NeedsReply {
			q.Set("needs_reply", "true")
		}
		if i.OpenIssues {
			q.Set("open_issues", "true")
		}
		target.RawQuery = q.Encode()
		return paged(discoveryCall[contract.RequestList](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil, false))
	})
	huma.Register(hapi, op("create-season-requests", "POST", "/api/v1/requests/seasons", "Submit a set of individual season requests atomically", "Requests"), func(ctx context.Context, i *SeasonRequestsInput) (*connectionOutput[contract.SeasonBatchResult], error) {
		return discoveryCall[contract.SeasonBatchResult](ctx, cfg, verifier, client, base.JoinPath("v1", "requests", "seasons"), "POST", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("create-media-request", "POST", "/api/v1/requests", "Create a media request under the account approval policy", "Requests"), func(ctx context.Context, i *MediaRequestInput) (*connectionOutput[contract.Request], error) {
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, base.JoinPath("v1", "requests"), "POST", i.Authorization, i.Body, false)
	})
	huma.Register(hapi, op("decide-media-request", "PATCH", "/api/v1/requests/{id}", "Approve or decline a pending request, or cancel an eligible request; enabled routes queue approved titles", "Requests"), func(ctx context.Context, i *MediaDecisionInput) (*connectionOutput[contract.Request], error) {
		return discoveryCall[contract.Request](ctx, cfg, verifier, client, base.JoinPath("v1", "requests", i.ID), "PATCH", i.Authorization, i.Body, false)
	})
}
