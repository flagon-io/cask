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

type SubtitleProfileWriteInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	IfMatch       string `header:"If-Match" required:"false"`
	Body          contract.SubtitleProfileList
}
type subtitleProfilesOutput struct {
	ETag         string `header:"ETag"`
	CacheControl string `header:"Cache-Control"`
	Body         contract.SubtitleProfiles
}

func registerSubtitleProfiles(api huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := func(id, method, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/subtitle-profiles", Summary: summary, Tags: []string{"Subtitles"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 412, 422, 428, 503}, MaxBodyBytes: 16384}
	}
	call := func(ctx context.Context, method, authorization string, body any) (*subtitleProfilesOutput, error) {
		out, err := discoveryCall[contract.SubtitleProfiles](ctx, cfg, verifier, client, base.JoinPath("v1", "subtitle-profiles"), method, authorization, body, true)
		if err != nil {
			return nil, err
		}
		return &subtitleProfilesOutput{Body: out.Body, ETag: `"rev-` + strconv.Itoa(out.Body.Revision) + `"`, CacheControl: "no-store"}, nil
	}
	huma.Register(api, op("get-subtitle-profiles", "GET", "List shared subtitle queue profiles"), func(ctx context.Context, i *IdentityInput) (*subtitleProfilesOutput, error) {
		return call(ctx, "GET", i.Authorization, nil)
	})
	huma.Register(api, op("set-subtitle-profiles", "PUT", "Replace shared subtitle requirements without changing library files"), func(ctx context.Context, i *SubtitleProfileWriteInput) (*subtitleProfilesOutput, error) {
		if err := authorizeAdmin(ctx, cfg, verifier, i.Authorization); err != nil {
			return nil, err
		}
		rev, err := fulfillmentRevision(i.IfMatch)
		if err != nil {
			return nil, err
		}
		return call(ctx, "PUT", i.Authorization, contract.SubtitleProfiles{Revision: rev, SubtitleProfileList: i.Body})
	})
}
