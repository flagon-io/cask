package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/pkg/requestid"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const audience = "cask-api"

type Config struct {
	CatalogURL       string
	DiscoveryURL     string
	NotificationsURL string
	AcquisitionURL   string
	TrustedProxies   string
	WebURL           string
	Issuer           string
	JWKSURL          string
	InternalToken    string
	CatalogViewers   string
	PlaybackViewers  string
	AdminSubjects    string
}

func ConfigFromEnv() Config {
	web := config.Env("CASK_WEB_URL", "http://127.0.0.1:3000")
	return Config{
		CatalogURL:       config.Env("CASK_CATALOG_URL", "http://127.0.0.1:8081"),
		DiscoveryURL:     config.Env("CASK_DISCOVERY_URL", "http://127.0.0.1:8082"),
		NotificationsURL: config.Env("CASK_NOTIFICATIONS_URL", "http://127.0.0.1:8083"),
		AcquisitionURL:   config.Env("CASK_ACQUISITION_URL", "http://127.0.0.1:8084"),
		TrustedProxies:   config.Env("CASK_TRUSTED_PROXIES", ""),
		WebURL:           web,
		Issuer:           config.Env("CASK_BASE_URL", "http://localhost:8080"),
		JWKSURL:          config.Env("CASK_JWKS_URL", web+"/api/auth/jwks"),
		PlaybackViewers:  config.Env("CASK_PLAYBACK_VIEWERS", ""),
		CatalogViewers:   config.Env("CASK_CATALOG_VIEWERS", ""),
		AdminSubjects:    config.Env("CASK_ADMIN_SUBJECTS", ""),
	}
}

type HealthBody struct {
	Service  string            `json:"service" doc:"Gateway service name"`
	Status   string            `json:"status" enum:"ok"`
	Services map[string]string `json:"services" doc:"Internal service health"`
}
type HealthOutput struct{ Body HealthBody }

type StatusBody struct {
	Name   string `json:"name"`
	Status string `json:"status" enum:"bootstrap"`
}
type StatusOutput struct{ Body StatusBody }

type IdentityInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
}
type IdentityBody struct {
	Subject        string `json:"subject" doc:"Authenticated Better Auth user ID"`
	Admin          bool   `json:"admin" doc:"Can manage Cask integration configuration"`
	PlaybackAccess bool   `json:"playback_access"`
	CatalogAccess  bool   `json:"catalogAccess"`
}
type IdentityOutput struct{ Body IdentityBody }

type InventoryInput struct {
	Cursor           string `query:"cursor" maxLength:"8192" doc:"Opaque cursor from Link. Expires after one hour. Omit offset when following a link."`
	Sort             string `query:"sort" enum:"title_desc,year_desc,year_asc,recent,added" doc:"Added includes dated media-server and local titles only. Default is title A–Z. Recent uses server added dates or local file modification times."`
	Genre            string `query:"genre" maxLength:"100" doc:"Case-insensitive genre from the source library."`
	MatchState       string `query:"match_state" enum:"unmatched,manual,metadata" doc:"Return individual local rows awaiting a match, manually linked, or eligible for a metadata refresh"`
	GroupTitles      bool   `query:"group_titles" doc:"Group unambiguous matches by media type and TMDB ID before pagination. Player filters keep their own source records."`
	ViewingHistory   bool   `query:"viewing_history" doc:"Include your latest saved track per title, including completions. Requires playback access."`
	ContinueWatching bool   `query:"continue_watching" doc:"Include your unfinished videos and next episodes on the unfiltered first page when playback access is granted."`
	Player           string `query:"player" pattern:"^[a-z0-9][a-z0-9_-]{0,47}$" doc:"Limit results to titles with an open link on this player source ID."`
	Authorization    string `header:"Authorization" required:"false" hidden:"true"`
	Query            string `query:"query" maxLength:"200" doc:"Case-insensitive title search"`
	Kind             string `query:"kind" enum:"movie,series"`
	Offset           int    `query:"offset" minimum:"0" default:"0"`
	Limit            int    `query:"limit" minimum:"1" maximum:"100" default:"25"`
}
type InventoryOutput struct {
	Link         string `header:"Link"`
	CacheControl string `header:"Cache-Control"`
	Body         contract.Inventory
}

func canViewCatalog(subject, allowed string) bool {
	for _, permission := range strings.Split(allowed, ",") {
		permission = strings.TrimSpace(permission)
		if permission == "*" || (permission != "" && permission == subject) {
			return true
		}
	}
	return false
}

func (cfg Config) isAdmin(principal auth.Principal) bool {
	if principal.Role == "owner" {
		return true
	}
	// Explicit subjects only: never allow an administration wildcard.
	for _, subject := range strings.Split(cfg.AdminSubjects, ",") {
		if subject = strings.TrimSpace(subject); subject != "" && subject != "*" && subject == principal.Subject {
			return true
		}
	}
	return false
}
func (cfg Config) canView(principal auth.Principal) bool {
	return cfg.isAdmin(principal) || canViewCatalog(principal.Subject, cfg.CatalogViewers)
}

func validURL(raw, label string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New(label + " must be an absolute HTTP(S) URL")
	}
	return u, nil
}

// New registers the public API through Huma, so the OpenAPI specification is
// generated by the very same operations that serve requests.
func New(cfg Config) (http.Handler, huma.API, error) {
	catalog, err := validURL(cfg.CatalogURL, "catalog URL")
	if err != nil {
		return nil, nil, err
	}
	discoveryEnabled := cfg.DiscoveryURL != ""
	if !discoveryEnabled {
		cfg.DiscoveryURL = "http://127.0.0.1:8082"
	}
	discovery, err := validURL(cfg.DiscoveryURL, "discovery URL")
	if err != nil {
		return nil, nil, err
	}
	notificationsEnabled := cfg.NotificationsURL != ""
	if !notificationsEnabled {
		cfg.NotificationsURL = "http://127.0.0.1:8083"
	}
	notifications, err := validURL(cfg.NotificationsURL, "notifications URL")
	if err != nil {
		return nil, nil, err
	}
	acquisitionEnabled := cfg.AcquisitionURL != ""
	if !acquisitionEnabled {
		cfg.AcquisitionURL = "http://127.0.0.1:8084"
	}
	acquisition, err := validURL(cfg.AcquisitionURL, "acquisition URL")
	if err != nil {
		return nil, nil, err
	}
	if cfg.Issuer == "" {
		cfg.Issuer = "http://localhost:8080"
	}
	if cfg.JWKSURL == "" {
		cfg.JWKSURL = "http://127.0.0.1:3000/api/auth/jwks"
	}
	verifier, err := auth.NewVerifier(cfg.Issuer, audience, cfg.JWKSURL)
	if err != nil {
		return nil, nil, err
	}

	mux := http.NewServeMux()
	spec := huma.DefaultConfig("Cask API", "0.1.0")
	spec.Info.Description = "Public API for the Cask self-hosted media management platform."
	spec.OpenAPIPath = "/api/v1/openapi"
	spec.DocsPath = "/api/v1/docs"
	spec.SchemasPath = "/api/v1/schemas"
	spec.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"browserSession": {Type: "apiKey", In: "cookie", Name: "better-auth.session_token", Description: "Same-origin Better Auth session, using its secure cookie name on HTTPS."},
		"bearerAuth":     {Type: "http", Scheme: "bearer", BearerFormat: "JWT", Description: "Short-lived Better Auth access token."},
	}
	hapi := humago.New(mux, spec)
	client := &http.Client{Timeout: 2 * time.Second}

	huma.Register(hapi, huma.Operation{
		OperationID: "get-health", Method: http.MethodGet, Path: "/healthz",
		Summary: "Check platform health", Tags: []string{"System"},
		Errors: []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*HealthOutput, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalog.JoinPath("healthz").String(), nil)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		requestid.Propagate(req)
		res, err := client.Do(req)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		services := map[string]string{"catalog": "ok"}
		if discoveryEnabled {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, discovery.JoinPath("healthz").String(), nil)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Discovery unavailable")
			}
			requestid.Propagate(req)
			res, err := client.Do(req)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Discovery unavailable")
			}
			res.Body.Close()
			if res.StatusCode != http.StatusOK {
				return nil, huma.Error503ServiceUnavailable("Discovery unavailable")
			}
			services["discovery"] = "ok"
			if res.Header.Get("X-Cask-Discovery") == "degraded" {
				services["discovery"] = "degraded"
			}
		}
		if notificationsEnabled {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, notifications.JoinPath("healthz").String(), nil)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Notifications unavailable")
			}
			requestid.Propagate(req)
			res, err := client.Do(req)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Notifications unavailable")
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				return nil, huma.Error503ServiceUnavailable("Notifications unavailable")
			}
			services["notifications"] = "ok"
		}
		if acquisitionEnabled {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, acquisition.JoinPath("healthz").String(), nil)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Acquisition unavailable")
			}
			requestid.Propagate(req)
			res, err := client.Do(req)
			if err != nil {
				return nil, huma.Error503ServiceUnavailable("Acquisition unavailable")
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				return nil, huma.Error503ServiceUnavailable("Acquisition unavailable")
			}
			services["acquisition"] = "ok"
		}
		return &HealthOutput{Body: HealthBody{Service: "api", Status: "ok", Services: services}}, nil
	})

	huma.Register(hapi, huma.Operation{
		OperationID: "get-status", Method: http.MethodGet, Path: "/api/v1/status",
		Summary: "Get platform status", Tags: []string{"System"},
	}, func(_ context.Context, _ *struct{}) (*StatusOutput, error) {
		return &StatusOutput{Body: StatusBody{Name: "Cask", Status: "bootstrap"}}, nil
	})

	huma.Register(hapi, huma.Operation{
		OperationID: "get-identity", Method: http.MethodGet, Path: "/api/v1/me",
		Summary: "Get authenticated identity", Tags: []string{"Identity"},
		Security: []map[string][]string{{"bearerAuth": {}}},
		Errors:   []int{http.StatusUnauthorized},
	}, func(ctx context.Context, input *IdentityInput) (*IdentityOutput, error) {
		principal, err := verifier.Verify(ctx, input.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		return &IdentityOutput{Body: IdentityBody{Subject: principal.Subject, Admin: cfg.isAdmin(principal), CatalogAccess: cfg.canView(principal), PlaybackAccess: cfg.canPlay(principal)}}, nil
	})

	inventoryClient := &http.Client{
		Timeout:       18 * time.Second,
		Transport:     &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 60 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	inventory := func(ctx context.Context, input *InventoryInput) (*InventoryOutput, error) {
		principal, err := verifier.Verify(ctx, input.Authorization)
		if err != nil {
			return nil, huma.Error401Unauthorized("Valid bearer token required")
		}
		if !cfg.canView(principal) {
			return nil, huma.Error403Forbidden("Catalog access is not enabled for this account")
		}
		if cfg.InternalToken == "" {
			return nil, huma.Error503ServiceUnavailable("Catalog service is not configured")
		}
		target := catalog.JoinPath("v1", "inventory")
		values := target.Query()
		values.Set("query", input.Query)
		values.Set("kind", input.Kind)
		if input.Sort != "" {
			values.Set("sort", input.Sort)
		}
		if input.Genre != "" {
			values.Set("genre", input.Genre)
		}
		if input.MatchState != "" {
			values.Set("match_state", input.MatchState)
		}
		if input.GroupTitles {
			values.Set("group_titles", "true")
		}
		if input.Player != "" {
			values.Set("player", input.Player)
		}
		if input.Cursor != "" {
			if input.Offset != 0 {
				return nil, huma.Error422UnprocessableEntity("Choose either cursor or offset")
			}
			values.Set("cursor", input.Cursor)
		} else if input.Offset != 0 {
			values.Set("offset", strconv.Itoa(input.Offset))
		}
		values.Set("limit", strconv.Itoa(input.Limit))
		target.RawQuery = values.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		req.Header.Set("Authorization", "Bearer "+cfg.InternalToken)
		req.Header.Set("X-Cask-Viewer", principal.Subject)
		personal := (input.ContinueWatching || input.ViewingHistory) && cfg.canPlay(principal)
		if personal {
			req.Header.Set("X-Cask-Subject", principal.Subject)
		}
		requestid.Propagate(req)
		res, err := inventoryClient.Do(req)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		defer res.Body.Close()
		if res.StatusCode == 422 {
			return nil, huma.Error422UnprocessableEntity(paging.ErrCursor.Error())
		}
		if res.StatusCode != http.StatusOK {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		const maxInventoryBytes = 2 << 20
		data, err := io.ReadAll(io.LimitReader(res.Body, maxInventoryBytes+1))
		if err != nil || len(data) > maxInventoryBytes {
			return nil, huma.Error503ServiceUnavailable("Catalog response too large")
		}
		var body contract.Inventory
		if err := json.Unmarshal(data, &body); err != nil || body.Items == nil || body.Sources == nil {
			return nil, huma.Error503ServiceUnavailable("Invalid catalog response")
		}
		if !personal || !input.ViewingHistory {
			body.ViewingHistory = nil
		}
		if !personal || !input.ContinueWatching {
			body.ContinueWatching = nil
		}
		if !personal {
			body.HistoryUnavailable = false
		}
		if input.ViewingHistory {
			values.Set("viewing_history", "true")
		}
		if input.ContinueWatching {
			values.Set("continue_watching", "true")
		}
		return &InventoryOutput{Link: paging.Links("/api/v1/catalog/inventory", values, res.Header), CacheControl: "no-store", Body: body}, nil
	}
	huma.Register(hapi, huma.Operation{
		OperationID: "get-catalog-inventory", Method: http.MethodGet, Path: "/api/v1/catalog/inventory",
		Summary: "Browse library titles and filter by media player", Tags: []string{"Catalog"},
		Security: []map[string][]string{{"bearerAuth": {}}},
		Errors:   []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable},
	}, inventory)
	huma.Register(hapi, huma.Operation{
		OperationID: "list-catalog-titles", Method: "GET", Path: "/api/v1/catalog/titles",
		Summary: "Page through titles as a bare list. Follow Link for the next or previous result set.", Tags: []string{"Catalog"},
		Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{401, 403, 422, 503},
	}, func(ctx context.Context, input *InventoryInput) (*pageOutput[[]contract.Item], error) {
		input.ViewingHistory = false
		input.ContinueWatching = false
		out, err := inventory(ctx, input)
		if err != nil {
			return nil, err
		}
		return &pageOutput[[]contract.Item]{CacheControl: out.CacheControl, Link: strings.ReplaceAll(out.Link, "</api/v1/catalog/inventory?", "</api/v1/catalog/titles?"), Body: out.Body.Items}, nil
	})

	registerPosters(hapi, cfg, catalog, verifier, inventoryClient)
	registerPlayback(hapi, cfg, catalog, acquisition, discovery, verifier, inventoryClient)
	registerConnections(hapi, cfg, catalog, verifier, inventoryClient)
	registerDiscovery(hapi, cfg, discovery, verifier, inventoryClient)
	registerFulfillment(hapi, cfg, discovery, catalog, verifier, inventoryClient)
	registerNotifications(hapi, cfg, notifications, verifier, inventoryClient)
	registerAcquisition(hapi, cfg, acquisition, verifier, inventoryClient)
	registerVPN(hapi, cfg, verifier, inventoryClient)

	// The public API namespace never falls through to Next.js.
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if cfg.WebURL != "" {
		web, err := validURL(cfg.WebURL, "web URL")
		if err != nil {
			return nil, nil, err
		}
		nets, err := parseProxyNetworks(cfg.TrustedProxies)
		if err != nil {
			return nil, nil, err
		}
		proxy := &httputil.ReverseProxy{
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(web)
				pr.SetXForwarded()
				pr.Out.Header.Del("X-Real-IP")
				if ip := nets.client(pr.In); ip != "" {
					pr.Out.Header.Set("X-Forwarded-For", ip)
				}
				pr.Out.Host = pr.In.Host
			},
		}
		// Registration is infrequent and a lost response is ambiguous. Use a
		// fresh upstream connection so it cannot race an idle web connection
		// closing. Leave identity and session handling with Better Auth.
		registration := *proxy
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.DisableKeepAlives = true
		registration.Transport = transport
		mux.Handle("POST /api/auth/sign-up/email", webForms(&registration))
		mux.Handle("/", webForms(proxy))
	}
	return requestid.Middleware(mux), hapi, nil
}

func Handler(cfg Config) (http.Handler, error) {
	h, _, err := New(cfg)
	return h, err
}
