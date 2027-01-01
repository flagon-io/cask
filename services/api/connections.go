package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/pkg/requestid"
	"github.com/flagon-io/cask/services/catalog/contract"
	discovery "github.com/flagon-io/cask/services/discovery/contract"
)

type ConnectionListInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
}
type LibraryRulesInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.LibraryRules
}
type RestrictedSearchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.RestrictedSearch
}
type RestrictedWatchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.RestrictedWatch
}
type CollectionInboxInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" required:"true" enum:"books,audiobooks,music,comics,magazines"`
	Body          contract.CollectionInboxRequest
}
type PublicationInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" required:"true" enum:"books,audiobooks,music,comics,magazines"`
	Body          contract.PublicationSettings
}
type VideoIndexInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	View          string `query:"view" enum:"all,changes,missing,issues,streams,unchecked"`
	Query         string `query:"q" maxLength:"100"`
	Offset        int    `query:"offset" minimum:"0" maximum:"500000"`
}
type VideoIndexScheduleInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.VideoIndexSettings
}
type LocalCollectionInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" required:"true" enum:"music,books,audiobooks,comics,magazines"`
	Offset        int    `query:"offset" minimum:"0" maximum:"20000"`
	Query         string `query:"q" maxLength:"100"`
	Issues        bool   `query:"issues"`
}
type ManagerQualityInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" required:"true" enum:"movie,series"`
}
type EpisodeComparisonInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	SeriesID      string `query:"series_id" required:"true" minLength:"1" maxLength:"128"`
	TVDBID        int    `query:"tvdb_id" required:"true" minimum:"1" maximum:"2147483647"`
	Library       string `query:"library" maxLength:"128"`
}
type ComparisonInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Kind          string `query:"kind" enum:"movie,series"`
	Status        string `query:"status" enum:"conflict,duplicate,unidentified,incomplete,manager_only,library_only,shared"`
	Query         string `query:"query" maxLength:"100"`
	Limit         int    `query:"limit" default:"25" minimum:"1" maximum:"100"`
	Cursor        string `query:"cursor" maxLength:"8192"`
}
type ConnectionWriteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.ConnectionInput
}
type ConnectionUpdateInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-z0-9][a-z0-9_-]{0,47}$"`
	Body          contract.ConnectionInput
}
type ConnectionDeleteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-z0-9][a-z0-9_-]{0,47}$"`
}
type pageOutput[T any] struct {
	CacheControl string `header:"Cache-Control"`
	Link         string `header:"Link" doc:"Follow prev and next URLs as supplied. Cursors expire after one hour."`
	Body         T
}

func paged[T any](out *connectionOutput[T], err error) (*pageOutput[T], error) {
	if err != nil {
		return nil, err
	}
	return &pageOutput[T]{out.CacheControl, out.links, out.Body}, nil
}

type connectionOutput[T any] struct {
	links        string
	CacheControl string `header:"Cache-Control"`
	Body         T
}

func authorizeAdmin(ctx context.Context, cfg Config, verifier *auth.Verifier, authorization string) error {
	principal, err := verifier.Verify(ctx, authorization)
	if err != nil {
		return huma.Error401Unauthorized("Valid bearer token required")
	}
	if !cfg.isAdmin(principal) {
		return huma.Error403Forbidden("Cask administrator access required")
	}
	return nil
}
func requestCatalog[T any](ctx context.Context, client *http.Client, cfg Config, target *url.URL, method string, input any) (*connectionOutput[T], error) {
	return requestService[T](ctx, client, cfg, target, method, input, nil, "Catalog")
}
func requestService[T any](ctx context.Context, client *http.Client, cfg Config, target *url.URL, method string, input any, headers http.Header, service string) (*connectionOutput[T], error) {
	if cfg.InternalToken == "" {
		return nil, huma.Error503ServiceUnavailable(service + " service is not configured")
	}
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return nil, huma.Error400BadRequest("Invalid input")
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, huma.Error503ServiceUnavailable(service + " unavailable")
	}
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.InternalToken)
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	requestid.Propagate(req)
	res, err := client.Do(req)
	if err != nil {
		return nil, huma.Error503ServiceUnavailable(service + " unavailable")
	}
	defer res.Body.Close()
	limit := 2 << 20
	if res.StatusCode == http.StatusOK {
		switch any((*T)(nil)).(type) {
		case *discovery.LocalImportJobs:
			// Up to 200 jobs, each with 12 source and destination paths.
			limit = 16 << 20
		case *discovery.Collection, *discovery.CollectionResult, *discovery.ListPreview:
			limit = discovery.MaxMovieSourceBytes
		}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil || len(data) > limit {
		return nil, huma.Error503ServiceUnavailable("Invalid " + service + " response")
	}
	if res.StatusCode != http.StatusOK {
		// Errors from our catalog contract are sanitized and never include input values.
		var detail struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &detail) != nil || detail.Message == "" {
			detail.Message = service + " request failed"
		}
		switch res.StatusCode {
		case 400:
			return nil, huma.Error400BadRequest(detail.Message)
		case 403:
			return nil, huma.Error403Forbidden(detail.Message)
		case 412:
			return nil, huma.Error412PreconditionFailed(detail.Message)
		case 422:
			return nil, huma.Error422UnprocessableEntity(detail.Message)
		case 409:
			return nil, huma.Error409Conflict(detail.Message)
		case 404:
			return nil, huma.Error404NotFound(detail.Message)
		default:
			return nil, huma.Error503ServiceUnavailable(service + " unavailable")
		}
	}
	var output T
	if err := json.Unmarshal(data, &output); err != nil {
		return nil, huma.Error503ServiceUnavailable("Invalid " + service + " response")
	}
	out := &connectionOutput[T]{CacheControl: "no-store", Body: output}
	// JoinPath on a bare origin can leave target.Path without the leading
	// slash. Match the normalized path from the actual HTTP request.
	path := req.URL.Path
	if service == "Catalog" && method == "GET" && strings.HasSuffix(path, "/v1/comparison") {
		out.links = paging.Links("/api/v1/catalog/comparison", target.Query(), res.Header)
	}
	if service == "Discovery" && method == "GET" {
		if i := strings.LastIndex(path, "/v1/requests/"); i >= 0 && strings.HasSuffix(path, "/episodes") {
			out.links = paging.Links("/api"+path[i:], target.Query(), res.Header)
		}
		for _, resource := range []string{"/v1/requests", "/v1/monitors", "/v1/skipped-releases", "/v1/fulfillment-history"} {
			if strings.HasSuffix(path, resource) {
				out.links = paging.Links("/api"+resource, target.Query(), res.Header)
				break
			}
		}
	}
	return out, nil
}
func registerConnections(hapi huma.API, cfg Config, catalog *url.URL, verifier *auth.Verifier, client *http.Client) {
	for _, op := range []struct{ method, id, summary string }{
		{"GET", "list-collection", "Browse the last local music, book, audiobook, magazine or comic scan"},
		{"POST", "scan-collection", "Refresh a local collection without modifying files"},
	} {
		huma.Register(hapi, huma.Operation{OperationID: op.id, Method: op.method, Path: "/api/v1/catalog/collections", Summary: op.summary, Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 422, 503}}, func(ctx context.Context, i *LocalCollectionInput) (*connectionOutput[contract.CollectionPage], error) {
			p, err := verifier.Verify(ctx, i.Authorization)
			if err != nil {
				return nil, huma.Error401Unauthorized("Valid bearer token required")
			}
			if !cfg.isAdmin(p) {
				return nil, huma.Error403Forbidden("Cask administrator access required")
			}
			target := catalog.JoinPath("v1", "collections")
			target.RawQuery = url.Values{"kind": {i.Kind}, "offset": {strconv.Itoa(i.Offset)}, "q": {i.Query}, "issues": {strconv.FormatBool(i.Issues)}}.Encode()
			return requestService[contract.CollectionPage](ctx, client, cfg, target, op.method, nil, http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, "Catalog")
		})
	}
	rules := func(ctx context.Context, authorization, method, scope string, body any) (*connectionOutput[contract.LibraryRules], error) {
		p, err := verifier.Verify(ctx, authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.canView(p) {
			return nil, huma.Error403Forbidden("Catalog access required")
		}
		headers := http.Header{"X-Cask-Viewer": {p.Subject}}
		if scope == "household-rules" && method == "PUT" {
			if !cfg.isAdmin(p) {
				return nil, huma.Error403Forbidden("Administrator access required to share collections")
			}
			headers.Set("X-Cask-Admin", "true")
		}
		return requestService[contract.LibraryRules](ctx, client, cfg, catalog.JoinPath("v1", scope), method, body, headers, "Catalog")
	}
	ruleOp := func(id, method, scope, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/catalog/" + scope, Summary: summary, Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 412, 422, 503}, MaxBodyBytes: 96 << 10}
	}
	huma.Register(hapi, ruleOp("get-library-rules", "GET", "library-rules", "Read your saved library collections"), func(ctx context.Context, i *ConnectionListInput) (*connectionOutput[contract.LibraryRules], error) {
		return rules(ctx, i.Authorization, "GET", "library-rules", nil)
	})
	huma.Register(hapi, ruleOp("save-library-rules", "PUT", "library-rules", "Replace your saved collections at the current revision"), func(ctx context.Context, i *LibraryRulesInput) (*connectionOutput[contract.LibraryRules], error) {
		return rules(ctx, i.Authorization, "PUT", "library-rules", i.Body)
	})
	huma.Register(hapi, ruleOp("get-household-rules", "GET", "household-rules", "List household library collections"), func(ctx context.Context, i *ConnectionListInput) (*connectionOutput[contract.LibraryRules], error) {
		return rules(ctx, i.Authorization, "GET", "household-rules", nil)
	})
	huma.Register(hapi, ruleOp("save-household-rules", "PUT", "household-rules", "Replace household collections at the current revision"), func(ctx context.Context, i *LibraryRulesInput) (*connectionOutput[contract.LibraryRules], error) {
		return rules(ctx, i.Authorization, "PUT", "household-rules", i.Body)
	})
	huma.Register(hapi, ruleOp("get-video-scan", "GET", "video-scan", "Check local movie and episode scanning without accessing file history"), func(ctx context.Context, i *ConnectionListInput) (*connectionOutput[contract.VideoScan], error) {
		p, err := verifier.Verify(ctx, i.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.canView(p) {
			return nil, huma.Error403Forbidden("Catalog access required")
		}
		return requestService[contract.VideoScan](ctx, client, cfg, catalog.JoinPath("v1", "video-scan"), "GET", nil, http.Header{"X-Cask-Viewer": {p.Subject}}, "Catalog")
	})
	privateOp := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/catalog/restricted/" + path, Summary: summary, Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 412, 422, 503}, MaxBodyBytes: 4096}
	}
	privateHeaders := func(ctx context.Context, authorization string) (http.Header, error) {
		p, err := verifier.Verify(ctx, authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.isAdmin(p) {
			return nil, huma.Error403Forbidden("Administrator required")
		}
		return http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, nil
	}
	for _, op := range []struct{ method, id, summary, suffix string }{
		{"GET", "get-video-index", "Review local movie and episode files and their change history", ""},
		{"POST", "scan-video-index", "Compare movie and episode files with the previous complete scan", ""},
		{"POST", "inspect-video-index", "Inspect the next batch of indexed movies and episodes without modifying files", "/streams"},
	} {
		huma.Register(hapi, huma.Operation{OperationID: op.id, Method: op.method, Path: "/api/v1/catalog/video-index" + op.suffix, Summary: op.summary, Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 422, 503}}, func(ctx context.Context, i *VideoIndexInput) (*connectionOutput[contract.VideoIndexPage], error) {
			h, err := privateHeaders(ctx, i.Authorization)
			if err != nil {
				return nil, err
			}
			target := catalog.JoinPath("v1", "video-index"+op.suffix)
			target.RawQuery = url.Values{"view": {i.View}, "q": {i.Query}, "offset": {strconv.Itoa(i.Offset)}}.Encode()
			return requestService[contract.VideoIndexPage](ctx, client, cfg, target, op.method, nil, h, "Catalog")
		})
	}
	huma.Register(hapi, huma.Operation{OperationID: "schedule-video-index", Method: "PUT", Path: "/api/v1/catalog/video-index", Summary: "Schedule local movie and episode file scans", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 412, 422, 503}}, func(ctx context.Context, i *VideoIndexScheduleInput) (*connectionOutput[contract.VideoIndexSettings], error) {
		h, err := privateHeaders(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.VideoIndexSettings](ctx, client, cfg, catalog.JoinPath("v1", "video-index"), "PUT", i.Body, h, "Catalog")
	})
	huma.Register(hapi, privateOp("restricted-access", "GET", "access", "Check access to a separate restricted library"), func(ctx context.Context, i *ConnectionListInput) (*connectionOutput[contract.RestrictedAccess], error) {
		h, err := privateHeaders(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.RestrictedAccess](ctx, client, cfg, catalog.JoinPath("v1", "restricted", "access"), "GET", nil, h, "Catalog")
	})
	huma.Register(hapi, privateOp("restricted-search", "POST", "search", "Scan and search the restricted library"), func(ctx context.Context, i *RestrictedSearchInput) (*connectionOutput[contract.RestrictedPage], error) {
		h, err := privateHeaders(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.RestrictedPage](ctx, client, cfg, catalog.JoinPath("v1", "restricted", "search"), "POST", i.Body, h, "Catalog")
	})
	huma.Register(hapi, privateOp("restricted-watch", "PUT", "watches", "Track or forget one restricted provider identity"), func(ctx context.Context, i *RestrictedWatchInput) (*connectionOutput[contract.RestrictedRevision], error) {
		h, err := privateHeaders(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.RestrictedRevision](ctx, client, cfg, catalog.JoinPath("v1", "restricted", "watches"), "PUT", i.Body, h, "Catalog")
	})
	huma.Register(hapi, huma.Operation{OperationID: "review-collection-inbox", Method: "POST", Path: "/api/v1/catalog/collections/inbox", Summary: "Preview or copy a watched release from the local collection inbox", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 422, 503}}, func(ctx context.Context, i *CollectionInboxInput) (*connectionOutput[contract.CollectionInbox], error) {
		p, err := verifier.Verify(ctx, i.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.isAdmin(p) {
			return nil, huma.Error403Forbidden("Cask administrator access required")
		}
		target := catalog.JoinPath("v1", "collections", "inbox")
		target.RawQuery = url.Values{"kind": {i.Kind}}.Encode()
		slow := &http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect, Timeout: 48 * time.Second}
		return requestService[contract.CollectionInbox](ctx, slow, cfg, target, "POST", i.Body, http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, "Catalog")
	})
	huma.Register(hapi, huma.Operation{OperationID: "set-publication-watches", Method: "PUT", Path: "/api/v1/catalog/collections/watches", Summary: "Set local music, book, audiobook, comic and magazine watches", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 412, 422, 503}}, func(ctx context.Context, i *PublicationInput) (*connectionOutput[contract.PublicationSettings], error) {
		p, err := verifier.Verify(ctx, i.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.isAdmin(p) {
			return nil, huma.Error403Forbidden("Cask administrator access required")
		}
		target := catalog.JoinPath("v1", "collections", "watches")
		target.RawQuery = url.Values{"kind": {i.Kind}}.Encode()
		return requestService[contract.PublicationSettings](ctx, client, cfg, target, "PUT", i.Body, http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, "Catalog")
	})
	huma.Register(hapi, huma.Operation{OperationID: "manager-quality-orders", Method: "GET", Path: "/api/v1/catalog/comparison/quality-profiles", Summary: "Preview supported Radarr or Sonarr quality orders", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 422, 503}},
		func(ctx context.Context, i *ManagerQualityInput) (*connectionOutput[contract.ManagerQualityOrders], error) {
			p, err := verifier.Verify(ctx, i.Authorization)
			if err != nil {
				return nil, huma.Error401Unauthorized("Valid bearer token required")
			}
			if !cfg.isAdmin(p) {
				return nil, huma.Error403Forbidden("Cask administrator access required")
			}
			target := catalog.JoinPath("v1", "comparison", "quality-profiles")
			target.RawQuery = url.Values{"kind": {i.Kind}}.Encode()
			return requestService[contract.ManagerQualityOrders](ctx, client, cfg, target, "GET", nil, http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, "Catalog")
		})
	huma.Register(hapi, huma.Operation{OperationID: "compare-episodes", Method: "GET", Path: "/api/v1/catalog/comparison/episodes", Summary: "Compare one Sonarr series with a matching library by episode number", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 409, 422, 503}},
		func(ctx context.Context, i *EpisodeComparisonInput) (*connectionOutput[contract.EpisodeComparison], error) {
			p, err := verifier.Verify(ctx, i.Authorization)
			if err != nil {
				return nil, huma.Error401Unauthorized("Valid bearer token required")
			}
			if !cfg.isAdmin(p) {
				return nil, huma.Error403Forbidden("Cask administrator access required")
			}
			target := catalog.JoinPath("v1", "comparison", "episodes")
			target.RawQuery = url.Values{"series_id": {i.SeriesID}, "tvdb_id": {strconv.Itoa(i.TVDBID)}, "library": {i.Library}}.Encode()
			return requestService[contract.EpisodeComparison](ctx, client, cfg, target, "GET", nil, http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}, "Catalog")
		})
	huma.Register(hapi, huma.Operation{OperationID: "compare-catalog", Method: "GET", Path: "/api/v1/catalog/comparison",
		Summary: "Compare manager and library inventories by provider ID", Tags: []string{"Catalog"},
		Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 422, 503}},
		func(ctx context.Context, i *ComparisonInput) (*pageOutput[contract.Comparison], error) {
			p, err := verifier.Verify(ctx, i.Authorization)
			if err != nil {
				return nil, huma.Error401Unauthorized("Valid bearer token required")
			}
			if !cfg.isAdmin(p) {
				return nil, huma.Error403Forbidden("Cask administrator access required")
			}
			target := catalog.JoinPath("v1", "comparison")
			q := url.Values{"limit": {strconv.Itoa(i.Limit)}}
			for key, value := range map[string]string{"kind": i.Kind, "status": i.Status, "query": i.Query, "cursor": i.Cursor} {
				if value != "" {
					q.Set(key, value)
				}
			}
			target.RawQuery = q.Encode()
			headers := http.Header{"X-Cask-Admin": {"true"}, "X-Cask-Viewer": {p.Subject}}
			return paged(requestService[contract.Comparison](ctx, client, cfg, target, "GET", nil, headers, "Catalog"))
		})
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Connections"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 503}, MaxBodyBytes: 8192}
	}
	huma.Register(hapi, op("list-connections", "GET", "/api/v1/catalog/connections", "List configured read-only integrations"), func(ctx context.Context, i *ConnectionListInput) (*connectionOutput[contract.ConnectionList], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[contract.ConnectionList](ctx, client, cfg, catalog.JoinPath("v1", "connections"), "GET", nil)
	})
	huma.Register(hapi, op("add-connection", "POST", "/api/v1/catalog/connections", "Save a read-only integration"), func(ctx context.Context, i *ConnectionWriteInput) (*connectionOutput[contract.Connection], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[contract.Connection](ctx, client, cfg, catalog.JoinPath("v1", "connections"), "POST", i.Body)
	})
	huma.Register(hapi, op("update-connection", "PUT", "/api/v1/catalog/connections/{id}", "Update a saved integration"), func(ctx context.Context, i *ConnectionUpdateInput) (*connectionOutput[contract.Connection], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[contract.Connection](ctx, client, cfg, catalog.JoinPath("v1", "connections", i.ID), "PUT", i.Body)
	})
	huma.Register(hapi, op("remove-connection", "DELETE", "/api/v1/catalog/connections/{id}", "Remove an integration from Cask without changing the source"), func(ctx context.Context, i *ConnectionDeleteInput) (*connectionOutput[contract.ConnectionRemoval], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[contract.ConnectionRemoval](ctx, client, cfg, catalog.JoinPath("v1", "connections", i.ID), "DELETE", nil)
	})
	huma.Register(hapi, op("test-connection", "POST", "/api/v1/catalog/connections/test", "Test candidate integration credentials without saving or writing to the source"), func(ctx context.Context, i *ConnectionWriteInput) (*connectionOutput[contract.ConnectionTest], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		return requestCatalog[contract.ConnectionTest](ctx, client, cfg, catalog.JoinPath("v1", "connections", "test"), "POST", i.Body)
	})
}
