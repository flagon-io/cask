package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type ShelfSearchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.ShelfSearch
}

type AcquisitionIDInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"`
}
type AcquisitionWriteInput struct {
	AcquisitionIDInput
	IfMatch     string `header:"If-Match" required:"false"`
	IfNoneMatch string `header:"If-None-Match" required:"false"`
	Body        contract.AcquisitionConnectionConfig
}
type AcquisitionDeleteInput struct {
	AcquisitionIDInput
	IfMatch string `header:"If-Match" required:"false"`
}
type CategoryProbeInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.CategoryProbe
}
type FormatTestInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.FormatSample
}
type SeedingRulesInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.SeedingRules
}
type AcquisitionTransfersInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Limit         int    `query:"limit" minimum:"1" maximum:"100" doc:"Page size across clients. Omit for the original 100 items per client."`
	Offset        int    `query:"offset" minimum:"0" maximum:"60000"`
	Query         string `query:"query" maxLength:"200" doc:"Match title, client, label, state or opaque transfer ID. Filter Deluge rules with ratio:pause, ratio:remove, ratio:continue or ratio:stop (unknown removal setting). Use goal:pending, goal:met, goal:risk or goal:unknown for seeding goals. Requires limit."`
	ObservedAt    string `query:"observed_at" maxLength:"64" doc:"Reuse a previous snapshot for paging. Refresh on conflict."`
}
type AcquisitionSearchInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Query         string `query:"query" minLength:"1" maxLength:"200" required:"true"`
	SourceID      string `query:"source_id" maxLength:"36" doc:"An enabled indexer UUID or tag:name to search enabled indexers with that local tag. Omit for all enabled indexers."`
	Category      int    `query:"category" minimum:"0" maximum:"9999999" default:"0"`
	Limit         int    `query:"limit" minimum:"1" maximum:"50" default:"25" doc:"Maximum results per enabled source"`
	Offset        int    `query:"offset" minimum:"0" maximum:"5000" default:"0" doc:"Offset per enabled source"`
}
type CrossSeedSearchInput struct {
	Authorization string `header:"Authorization" hidden:"true" required:"false"`
	Body          contract.CrossSeedSearch
}
type CrossSeedCreateInput struct {
	Authorization string `header:"Authorization" hidden:"true" required:"false"`
	Body          contract.CrossSeedCreate
}
type AcquisitionOutput struct {
	CacheControl string `header:"Cache-Control"`
	ETag         string `header:"ETag"`
	Body         contract.AcquisitionConnection
}

func acquisitionCall[T any](ctx context.Context, cfg Config, verifier *auth.Verifier, client *http.Client, target *url.URL, method, authorization string, input any) (*connectionOutput[T], error) {
	if err := authorizeAdmin(ctx, cfg, verifier, authorization); err != nil {
		return nil, err
	}
	h := http.Header{}
	h.Set("X-Cask-Admin", "true")
	return requestService[T](ctx, client, cfg, target, method, input, h, "Acquisition")
}
func acquisitionOutput(v *connectionOutput[contract.AcquisitionConnection], err error) (*AcquisitionOutput, error) {
	if err != nil {
		return nil, err
	}
	return &AcquisitionOutput{CacheControl: "no-store", ETag: `"rev-` + strconv.Itoa(v.Body.Revision) + `"`, Body: v.Body}, nil
}

// Browser-backed XML reads have their own deadline. Keep ordinary catalog
// reads and all mutation paths on the existing shorter client.
func sourceReadClient(client *http.Client) *http.Client {
	return &http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect, Timeout: 48 * time.Second}
}

func registerAcquisition(hapi huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := func(id, method, path, summary string) huma.Operation {
		limit := int64(16384)
		switch id {
		case "test-release-format":
			limit = 65536
		}
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Acquisition"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 412, 422, 428, 503}, MaxBodyBytes: limit}
	}
	huma.Register(hapi, op("search-collection-releases", "POST", "/api/v1/acquisition/collections/search", "Review a missing collection release or confirm a verified torrent"), func(ctx context.Context, i *ShelfSearchInput) (*connectionOutput[contract.ShelfSearchResult], error) {
		return acquisitionCall[contract.ShelfSearchResult](ctx, cfg, verifier, sourceReadClient(client), base.JoinPath("v1", "collections", "search"), "POST", i.Authorization, i.Body)
	})
	huma.Register(hapi, op("detect-source-categories", "POST", "/api/v1/acquisition/categories/detect", "Detect movie and TV categories on an unsaved indexer"), func(ctx context.Context, i *CategoryProbeInput) (*connectionOutput[contract.CategoryMapping], error) {
		return acquisitionCall[contract.CategoryMapping](ctx, cfg, verifier, sourceReadClient(client), base.JoinPath("v1", "categories", "detect"), "POST", i.Authorization, i.Body)
	})
	huma.Register(hapi, op("test-release-format", "POST", "/api/v1/acquisition/format-test", "Test release labels, resolution, codec and scoring without searching or downloading"), func(ctx context.Context, i *FormatTestInput) (*connectionOutput[contract.FormatResult], error) {
		return acquisitionCall[contract.FormatResult](ctx, cfg, verifier, client, base.JoinPath("v1", "format-test"), "POST", i.Authorization, i.Body)
	})
	seeds := base.JoinPath("v1", "cross-seeds")
	huma.Register(hapi, op("list-cross-seeds", "GET", "/api/v1/acquisition/cross-seeds", "List private sources and recent cross-seeding jobs"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.CrossSeedOverview], error) {
		return acquisitionCall[contract.CrossSeedOverview](ctx, cfg, verifier, client, seeds, "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("search-cross-seeds", "POST", "/api/v1/acquisition/cross-seeds/search", "Inspect torrent metadata on another private tracker"), func(ctx context.Context, i *CrossSeedSearchInput) (*connectionOutput[contract.CrossSeedMatches], error) {
		return acquisitionCall[contract.CrossSeedMatches](ctx, cfg, verifier, sourceReadClient(client), seeds.JoinPath("search"), "POST", i.Authorization, i.Body)
	})
	huma.Register(hapi, op("create-cross-seed", "POST", "/api/v1/acquisition/cross-seeds", "Verify a separate copy and seed a selected torrent with Deluge"), func(ctx context.Context, i *CrossSeedCreateInput) (*connectionOutput[contract.CrossSeedJob], error) {
		return acquisitionCall[contract.CrossSeedJob](ctx, cfg, verifier, sourceReadClient(client), seeds, "POST", i.Authorization, i.Body)
	})
	goals := base.JoinPath("v1", "seeding-goals")
	huma.Register(hapi, op("get-seeding-goals", "GET", "/api/v1/acquisition/seeding-goals", "Get Deluge tracker seeding goals"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.SeedingSettings], error) {
		return acquisitionCall[contract.SeedingSettings](ctx, cfg, verifier, client, goals, "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("put-seeding-goals", "PUT", "/api/v1/acquisition/seeding-goals", "Set Deluge tracker seeding goals and new torrent protection"), func(ctx context.Context, i *SeedingRulesInput) (*connectionOutput[contract.SeedingSettings], error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return acquisitionCall[contract.SeedingSettings](ctx, cfg, verifier, client, goals, "PUT", i.Authorization, contract.SeedingSettings{Revision: rev, SeedingRules: i.Body})
	})
	huma.Register(hapi, op("list-acquisition-adapters", "GET", "/api/v1/acquisition/adapters", "Discover installed acquisition adapters, protocols and authentication"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.AcquisitionAdapters], error) {
		return acquisitionCall[contract.AcquisitionAdapters](ctx, cfg, verifier, client, base.JoinPath("v1", "adapters"), "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("list-acquisition-connections", "GET", "/api/v1/acquisition/connections", "List indexers and transfer clients; credentials are write-only"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.AcquisitionConnections], error) {
		return acquisitionCall[contract.AcquisitionConnections](ctx, cfg, verifier, client, base.JoinPath("v1", "connections"), "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("get-acquisition-connection", "GET", "/api/v1/acquisition/connections/{id}", "Read a saved acquisition connection and revision"), func(ctx context.Context, i *AcquisitionIDInput) (*AcquisitionOutput, error) {
		return acquisitionOutput(acquisitionCall[contract.AcquisitionConnection](ctx, cfg, verifier, client, base.JoinPath("v1", "connections", i.ID), "GET", i.Authorization, nil))
	})
	huma.Register(hapi, op("put-acquisition-connection", "PUT", "/api/v1/acquisition/connections/{id}", "Create or conditionally edit an acquisition connection"), func(ctx context.Context, i *AcquisitionWriteInput) (*AcquisitionOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision := 0
		if i.IfNoneMatch == "*" && i.IfMatch == "" {
		} else if i.IfNoneMatch == "" && i.IfMatch != "" {
			var err error
			revision, err = fulfillmentRevision(i.IfMatch)
			if err != nil {
				return nil, err
			}
			if revision < 1 {
				return nil, huma.Error400BadRequest("Use If-None-Match: * to create")
			}
		} else {
			return nil, huma.Error428PreconditionRequired("Use If-None-Match: * to create or If-Match: \"rev-N\" to edit")
		}
		return acquisitionOutput(acquisitionCall[contract.AcquisitionConnection](ctx, cfg, verifier, client, base.JoinPath("v1", "connections", i.ID), "PUT", i.Authorization, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: i.Body, Revision: revision}))
	})
	remove := op("remove-acquisition-connection", "DELETE", "/api/v1/acquisition/connections/{id}", "Remove only Cask's connection; do not alter the upstream client")
	remove.DefaultStatus = 204
	huma.Register(hapi, remove, func(ctx context.Context, i *AcquisitionDeleteInput) (*struct{}, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		revision, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		if revision < 1 {
			return nil, huma.Error400BadRequest("Invalid connection revision")
		}
		target := base.JoinPath("v1", "connections", i.ID)
		target.RawQuery = url.Values{"revision": {strconv.Itoa(revision)}}.Encode()
		_, err = acquisitionCall[contract.AcquisitionAck](ctx, cfg, verifier, client, target, "DELETE", i.Authorization, nil)
		return nil, err
	})
	huma.Register(hapi, op("probe-acquisition-connection", "GET", "/api/v1/acquisition/connections/{id}/probe", "Read indexer capabilities or the client transfer queue"), func(ctx context.Context, i *AcquisitionIDInput) (*connectionOutput[contract.AcquisitionProbe], error) {
		return acquisitionCall[contract.AcquisitionProbe](ctx, cfg, verifier, sourceReadClient(client), base.JoinPath("v1", "connections", i.ID, "probe"), "GET", i.Authorization, nil)
	})
	huma.Register(hapi, op("search-acquisition-releases", "GET", "/api/v1/acquisition/releases", "Search enabled user-configured indexers for metadata only"), func(ctx context.Context, i *AcquisitionSearchInput) (*pageOutput[contract.AcquisitionSearchResult], error) {
		target := base.JoinPath("v1", "releases")
		target.RawQuery = url.Values{"query": {i.Query}, "source_id": {i.SourceID}, "category": {strconv.Itoa(i.Category)}, "limit": {strconv.Itoa(i.Limit)}, "offset": {strconv.Itoa(i.Offset)}}.Encode()
		out, err := paged(acquisitionCall[contract.AcquisitionSearchResult](ctx, cfg, verifier, sourceReadClient(client), target, "GET", i.Authorization, nil))
		if err != nil {
			return nil, err
		}
		more := false
		for _, source := range out.Body.Sources {
			if source.Truncated {
				more = true
				break
			}
		}
		out.Link = providerLinks("/api/v1/acquisition/releases", target.Query(), "offset", 0, i.Offset, i.Limit, 5000, more)
		return out, nil
	})
	huma.Register(hapi, op("list-acquisition-transfers", "GET", "/api/v1/acquisition/transfers", "Observe existing client queues without controlling downloads"), func(ctx context.Context, i *AcquisitionTransfersInput) (*connectionOutput[contract.AcquisitionTransferOverview], error) {
		target := base.JoinPath("v1", "transfers")
		q := target.Query()
		if i.Limit > 0 {
			q.Set("limit", strconv.Itoa(i.Limit))
		}
		if i.Offset != 0 {
			q.Set("offset", strconv.Itoa(i.Offset))
		}
		if i.Query != "" {
			q.Set("query", i.Query)
		}
		if i.ObservedAt != "" {
			q.Set("observed_at", i.ObservedAt)
		}
		target.RawQuery = q.Encode()
		return acquisitionCall[contract.AcquisitionTransferOverview](ctx, cfg, verifier, client, target, "GET", i.Authorization, nil)
	})
}
