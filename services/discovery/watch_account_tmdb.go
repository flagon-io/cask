package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

var watchAccountID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// The standard metadata API uses v3. Keep custom provider prefixes (including
// isolated fixtures) and never follow redirects with either kind of credential.
func (t tmdb) accountBase() *url.URL {
	u := *t.base
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/3")
	u.RawPath = ""
	return u.JoinPath("4")
}

type accountAuthResponse struct {
	Success      bool   `json:"success"`
	RequestToken string `json:"request_token"`
	AccessToken  string `json:"access_token"`
	AccountID    string `json:"account_id"`
}

func (t tmdb) trustedAccountEndpoint() bool {
	return t.base.Scheme == "https" || net.ParseIP(t.base.Hostname()).IsLoopback()
}

func (t tmdb) authorizeAccount(ctx context.Context, app, challenge string) (accountAuthResponse, error) {
	var none accountAuthResponse
	if !t.trustedAccountEndpoint() {
		return none, failure(503, "Private watchlists require an HTTPS metadata provider.")
	}
	if app == "" {
		return none, failure(503, "TMDB is not configured")
	}
	path := "request_token"
	in := map[string]string{}
	if challenge != "" {
		path = "access_token"
		in["request_token"] = challenge
	}
	body, _ := json.Marshal(in)
	unavailable := failure(503, "Could not contact TMDB for approval. Try again later.")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.accountBase().JoinPath("auth", path).String(), bytes.NewReader(body))
	if err != nil {
		return none, unavailable
	}
	req.Header.Set("Authorization", "Bearer "+app)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := t.client.Do(req)
	if err != nil {
		return none, unavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		if challenge != "" && (res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 400) {
			return none, failure(409, "Approve the connection on TMDB first. If approval expired, start again.")
		}
		return none, unavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	var out accountAuthResponse
	if err != nil || len(data) > 16384 || json.Unmarshal(data, &out) != nil || !out.Success {
		return none, unavailable
	}
	if challenge == "" {
		if out.RequestToken == "" || !validToken(out.RequestToken) {
			return none, unavailable
		}
	} else if out.AccessToken == "" || !validToken(out.AccessToken) || !watchAccountID.MatchString(out.AccountID) {
		return none, unavailable
	}
	return out, nil
}

// Replace the private shelf only after both sets of pages agree on counts.
// A moving page boundary can otherwise look like a deletion.
func (t tmdb) accountTitles(ctx context.Context, account watchAccount) ([]contract.Media, error) {
	invalid := failure(503, "Could not verify the full TMDB watchlist. Try again later.")
	if !t.trustedAccountEndpoint() || account.Base != t.accountBase().String() {
		return nil, invalid
	}
	lists := [2][]contract.Media{}
	for index, kind := range []string{"movie", "series"} {
		seen := map[int]bool{}
		pages, total := 0, 0
		for page := 1; ; page++ {
			target := t.accountBase().JoinPath("account", account.AccountID, providerKind(kind), "watchlist")
			target.RawQuery = url.Values{"page": {strconv.Itoa(page)}, "sort_by": {"created_at.desc"}}.Encode()
			var raw struct {
				Page    int         `json:"page"`
				Pages   *int        `json:"total_pages"`
				Total   *int        `json:"total_results"`
				Results []tmdbMedia `json:"results"`
			}
			if err := t.get(ctx, account.Token, target, &raw); err != nil {
				return nil, err
			}
			if raw.Page != page || raw.Pages == nil || raw.Total == nil || raw.Results == nil || *raw.Total < 0 || *raw.Pages < 0 {
				return nil, invalid
			}
			if page == 1 {
				pages, total = *raw.Pages, *raw.Total
				if total > maxAccountListSize || pages > 50 {
					return nil, failure(409, "The watchlist exceeds 1,000 titles or 50 pages per media type.")
				}
			}
			if pages != *raw.Pages || total != *raw.Total || total > 0 && (len(raw.Results) == 0 || pages == 0) || total == 0 && pages > 1 {
				return nil, invalid
			}
			for _, row := range raw.Results {
				if row.ID < 1 || row.ID > 2147483647 || seen[row.ID] || row.MediaType != "" && row.MediaType != providerKind(kind) {
					return nil, invalid
				}
				seen[row.ID] = true
				if row.Adult {
					continue
				}
				m, ok := row.media(kind)
				if !ok {
					return nil, invalid
				}
				lists[index] = append(lists[index], bookmark(m))
			}
			if page >= pages {
				break
			}
		}
		if len(seen) != total {
			return nil, invalid
		}
	}
	var items []contract.Media
	for i := 0; i < max(len(lists[0]), len(lists[1])); i++ {
		for _, list := range lists {
			if i < len(list) {
				items = append(items, list[i])
			}
		}
	}
	return items, nil
}
