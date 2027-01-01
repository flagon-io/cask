package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type streamOpenInput struct {
	IdentityInput
	Body contract.StreamTitle
}
type StreamIDInput struct {
	IdentityInput
	ID string `path:"id" pattern:"^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"`
}
type streamDecisionInput struct {
	StreamIDInput
	Body contract.Decision
}

func registerStreams(api huma.API, cfg Config, verifier *auth.Verifier, client *http.Client, base *url.URL, op func(string, string, string, string) huma.Operation) {
	target := base.JoinPath("v1", "streams")
	authorize := func(ctx context.Context, raw string) (http.Header, error) {
		p, err := verifier.Verify(ctx, raw)
		if err != nil {
			return nil, huma.Error401Unauthorized("Sign in to stream")
		}
		if !cfg.canPlay(p) {
			return nil, huma.Error403Forbidden("Playback access required")
		}
		h := http.Header{}
		h.Set("X-Cask-Subject", p.Subject)
		h.Set("X-Cask-Admin", strconv.FormatBool(cfg.isAdmin(p)))
		h.Set("X-Cask-Catalog-Access", "true")
		return h, nil
	}
	const route = "/api/v1/streams"
	huma.Register(api, op("list-streams", "GET", route, "List your stream requests and pending administrator reviews"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.StreamTickets], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.StreamTickets](ctx, client, cfg, target, "GET", nil, h, "Discovery")
	})
	open := op("request-stream", "POST", route, "Request temporary playback without a library download")
	open.DefaultStatus = 200
	huma.Register(api, open, func(ctx context.Context, i *streamOpenInput) (*connectionOutput[contract.StreamTicket], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.StreamTicket](ctx, client, cfg, target, "POST", i.Body, h, "Discovery")
	})
	huma.Register(api, op("review-stream", "PUT", route+"/{id}", "Review or cancel a temporary playback request"), func(ctx context.Context, i *streamDecisionInput) (*connectionOutput[contract.StreamTicket], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.StreamTicket](ctx, client, cfg, target.JoinPath(i.ID), "PUT", i.Body, h, "Discovery")
	})
	start := op("start-stream", "POST", route+"/{id}/start", "Search configured sources and buffer an approved stream")
	start.DefaultStatus = 200
	slow := *client
	slow.Timeout = 100 * time.Second
	huma.Register(api, start, func(ctx context.Context, i *StreamIDInput) (*connectionOutput[contract.MovieWatch], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.MovieWatch](ctx, &slow, cfg, target.JoinPath(i.ID, "start"), "POST", nil, h, "Discovery")
	})
}
