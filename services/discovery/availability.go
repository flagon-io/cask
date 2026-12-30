package discovery

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type catalogClient struct {
	target           *url.URL
	token            string
	client           *http.Client
	delegationClient *http.Client
}

// ConnectCatalog configures an authenticated HTTP boundary, even when both
// modules run inside cmd/cask. Call once during initialization.
func (s *Service) ConnectCatalog(base, token string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || token == "" {
		return errors.New("invalid catalog connection")
	}
	s.catalog = &catalogClient{target: u.JoinPath("v1", "availability"), token: token, client: &http.Client{
		Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 60 * time.Second},
	}, delegationClient: &http.Client{Timeout: 50 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second}}}
	return nil
}

// Notify before reporting success so playback can see the published file.
// An offline or older Catalog falls back to snapshot expiry. Never retry a
// completed filesystem operation because the cache notification failed.
func (c *catalogClient) invalidateInventory(ctx context.Context) {
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_ = c.callDelegation(ctx, c.client, c.target.JoinPath("invalidate"), http.MethodPost, nil, &struct{}{})
}

// Unknown availability is not a denial of a request. A slow initial inventory
// refresh continues in catalog; later requests can use the fresh snapshot.
func (s *Service) enrich(ctx context.Context, items []contract.Media) {
	s.enrichMedia(ctx, items, false)
}
func (s *Service) enrichMedia(ctx context.Context, items []contract.Media, includePlayers bool) {
	if len(items) == 0 {
		return
	}
	q := catalog.AvailabilityQuery{Items: make([]catalog.MediaIdentity, 0, len(items))}
	for i := range items {
		items[i].Availability = "unknown"
		q.Items = append(q.Items, catalog.MediaIdentity{Kind: items[i].Kind, TMDBID: items[i].TMDBID, TVDBID: items[i].TVDBID})
	}
	if s.catalog == nil {
		return
	}
	// Large collection batches may include player links on every match. Use
	// the bounded catalog client so the whole response fits before applying it.
	var out catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.client, s.catalog.target, http.MethodPost, q, &out) != nil || len(out.Items) != len(items) {
		return
	}
	for i, v := range out.Items {
		if v.MediaIdentity != q.Items[i] {
			return
		}
		switch v.State {
		case "on_server", "managed", "no_match", "unknown":
		default:
			return
		}
	}
	for i, v := range out.Items {
		items[i].Availability = v.State
		if includePlayers {
			items[i].Players = v.Players
		}
	}
}
