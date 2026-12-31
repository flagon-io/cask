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

type ProfileReviewInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.ProfilePack
}
type PresetSyncInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.PresetSync
}
type ProfileWriteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.ProfileList
}
type profilesOutput struct {
	ETag         string `header:"ETag"`
	CacheControl string `header:"Cache-Control"`
	Body         contract.QualityProfiles
}

func registerProfiles(api huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	registerSubtitleProfiles(api, cfg, base, verifier, client)
	op := func(id, method, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/quality-profiles", Summary: summary, Tags: []string{"Fulfillment"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 412, 422, 428, 503}, MaxBodyBytes: contract.MaxProfileBytes}
	}
	call := func(ctx context.Context, method, authorization string, body any) (*profilesOutput, error) {
		out, err := discoveryCall[contract.QualityProfiles](ctx, cfg, verifier, client, base.JoinPath("v1", "quality-profiles"), method, authorization, body, true)
		if err != nil {
			return nil, err
		}
		return &profilesOutput{Body: out.Body, ETag: `"rev-` + strconv.Itoa(out.Body.Revision) + `"`, CacheControl: "no-store"}, nil
	}
	presets := op("review-shared-presets", "GET", "Review profiles from the read-only shared preset file")
	presets.Path += "/presets"
	huma.Register(api, presets, func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.ProfileReview], error) {
		return discoveryCall[contract.ProfileReview](ctx, cfg, verifier, client, base.JoinPath("v1", "quality-profiles", "presets"), "GET", i.Authorization, nil, true)
	})
	sync := op("sync-shared-presets", "PUT", "Apply selected shared presets and remember local overrides")
	sync.Path += "/presets"
	huma.Register(api, sync, func(ctx context.Context, i *PresetSyncInput) (*profilesOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		body := contract.PresetUpdate{Revision: rev, PresetSync: i.Body}
		out, err := discoveryCall[contract.QualityProfiles](ctx, cfg, verifier, client, base.JoinPath("v1", "quality-profiles", "presets"), "PUT", i.Authorization, body, true)
		if err != nil {
			return nil, err
		}
		return &profilesOutput{Body: out.Body, ETag: `"rev-` + strconv.Itoa(out.Body.Revision) + `"`, CacheControl: "no-store"}, nil
	})
	review := op("review-quality-profiles", "POST", "Validate a portable profile file and identify local overrides without saving")
	review.Path += "/review"
	huma.Register(api, review, func(ctx context.Context, i *ProfileReviewInput) (*connectionOutput[contract.ProfileReview], error) {
		return discoveryCall[contract.ProfileReview](ctx, cfg, verifier, client, base.JoinPath("v1", "quality-profiles", "review"), "POST", i.Authorization, i.Body, true)
	})
	huma.Register(api, op("get-quality-profiles", "GET", "List saved quality defaults for movie and episode monitoring"), func(ctx context.Context, i *IdentityInput) (*profilesOutput, error) {
		return call(ctx, "GET", i.Authorization, nil)
	})
	huma.Register(api, op("set-quality-profiles", "PUT", "Replace saved defaults without changing existing rules or monitors"), func(ctx context.Context, i *ProfileWriteInput) (*profilesOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return call(ctx, "PUT", i.Authorization, contract.QualityProfiles{Revision: rev, ProfileList: i.Body})
	})
}
