package api

import (
	"context"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type MemberAccessInput struct {
	IdentityInput
	Body struct {
		Subjects []string `json:"subjects" minItems:"1" maxItems:"25"`
	}
}

type ConfiguredAccess struct {
	Subject  string `json:"subject"`
	Admin    bool   `json:"admin"`
	Catalog  bool   `json:"catalog"`
	Playback bool   `json:"playback"`
}

type MemberGrantInput struct {
	IdentityInput
	Body contract.MemberGrantWrite
}

func registerMembers(hapi huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/members/" + path, Summary: summary, Tags: []string{"Members"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 409, 422, 503}, MaxBodyBytes: 16384}
	}
	huma.Register(hapi, op("member-access", "POST", "access", "Resolve configured access for member IDs. The owner has full access independently."), func(ctx context.Context, i *MemberAccessInput) (*connectionOutput[[]ConfiguredAccess], error) {
		admin, err := verifier.Verify(ctx, i.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.isAdmin(admin) {
			return nil, huma.Error403Forbidden("Cask administrator access required")
		}
		var rows []ConfiguredAccess
		for _, id := range i.Body.Subjects {
			if id == "" || len(id) > 256 || id == "*" {
				return nil, huma.Error400BadRequest("Invalid member ID")
			}
			p := auth.Principal{Subject: id}
			rows = append(rows, ConfiguredAccess{Subject: id, Admin: cfg.isAdmin(p), Catalog: cfg.canView(p), Playback: cfg.canPlay(p)})
		}
		return &connectionOutput[[]ConfiguredAccess]{Body: rows}, nil
	})
	huma.Register(hapi, op("update-member-grant", "PUT", "request-grant", "Set or clear a member request override without replacing other accounts"), func(ctx context.Context, i *MemberGrantInput) (*connectionOutput[contract.RequestPolicy], error) {
		return discoveryCall[contract.RequestPolicy](ctx, cfg, verifier, client, base.JoinPath("v1", "member-grant"), "PUT", i.Authorization, i.Body, true)
	})
}
