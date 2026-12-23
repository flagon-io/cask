package api

import (
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/requestid"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type posterInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[a-f0-9]{64}$"`
}

func registerPosters(api huma.API, cfg Config, base *url.URL, verifier *auth.Verifier, client *http.Client) {
	op := huma.Operation{OperationID: "get-catalog-poster", Method: "GET", Path: "/api/v1/catalog/posters/{id}", Summary: "Load a library poster using its inventory key", Tags: []string{"Catalog"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 404, 503},
		Responses: map[string]*huma.Response{"200": {Description: "Poster artwork", Content: map[string]*huma.MediaType{"image/*": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}}}}
	huma.Register(api, op, func(ctx context.Context, i *posterInput) (*huma.StreamResponse, error) {
		p, err := verifier.Verify(ctx, i.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Sign in to view library posters")
		}
		if !cfg.canView(p) {
			return nil, huma.Error403Forbidden("Catalog access required")
		}
		if cfg.InternalToken == "" {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("v1", "posters", i.ID).String(), nil)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		req.Header.Set("Authorization", "Bearer "+cfg.InternalToken)
		requestid.Propagate(req)
		res, err := client.Do(req)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, huma.Error404NotFound("Poster unavailable")
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, contract.MaxPosterBytes+1))
		if err != nil || len(data) > contract.MaxPosterBytes {
			return nil, huma.Error404NotFound("Poster unavailable")
		}
		typ := http.DetectContentType(data)
		if typ != "image/jpeg" && typ != "image/webp" && typ != "image/png" {
			return nil, huma.Error404NotFound("Poster unavailable")
		}
		return &huma.StreamResponse{Body: func(c huma.Context) {
			c.SetHeader("Content-Type", typ)
			c.SetHeader("Cache-Control", "private, no-store")
			c.SetHeader("Cross-Origin-Resource-Policy", "same-origin")
			c.SetHeader("X-Content-Type-Options", "nosniff")
			c.SetStatus(200)
			_, _ = c.BodyWriter().Write(data)
		}}, nil
	})
}
