package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

// Verify the reviewed identities with the configured provider. Browser titles,
// artwork URLs and external IDs are never persisted as trusted metadata.
func (s *Service) matchLibrary(ctx context.Context, batch catalog.LocalMatchBatch) (catalog.MatchResult, error) {
	var out catalog.MatchResult
	if s.catalog == nil {
		return out, failure(503, "Catalog unavailable")
	}
	if len(batch.Changes) == 0 || len(batch.Changes) > 12 {
		return out, failure(400, "Choose 1 to 12 titles")
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	seen := map[string]bool{}
	for _, e := range batch.Changes {
		if seen[e.ItemID] || len(e.ItemID) != 77 || len(e.Token) != 64 || !validKind(e.Kind) || e.TMDBID < 0 || e.TMDBID > 2147483647 {
			return out, failure(400, "Choose each local title once with its current review token")
		}
		seen[e.ItemID] = true
	}
	token := s.token()
	verified := make([]catalog.VerifiedMatch, len(batch.Changes))
	errs := make([]error, len(verified))
	var wg sync.WaitGroup
	// Three fixed workers bound concurrent metadata requests for a batch.
	for worker := range min(3, len(verified)) {
		wg.Go(func() {
			for i := worker; i < len(verified); i += 3 {
				e := batch.Changes[i]
				v := catalog.VerifiedMatch{LocalMatchChange: e}
				if e.TMDBID > 0 {
					m, err := s.provider.detail(ctx, token, e.Kind, e.TMDBID)
					if err != nil {
						errs[i] = err
						return
					}
					v.Title, v.TVDBID, v.Genres = m.Title, m.TVDBID, m.Genres
					v.Year, _ = strconv.Atoi(m.Year)
					if e.Refresh {
						if v.Year < 1000 || m.ReleaseDate == "" {
							errs[i] = failure(409, "A title is missing a verified premiere date. No metadata was changed.")
							return
						}
						v.Metadata = &catalog.LocalMetadata{Overview: m.Overview, PosterURL: m.PosterURL, RuntimeMinutes: m.RuntimeMinutes, SeasonCount: m.SeasonCount, Rating: m.Rating}
					}
				}
				verified[i] = v
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return out, err
		}
	}
	data, err := json.Marshal(verified)
	if err != nil {
		return out, err
	}
	dest := s.catalog.target.JoinPath("..", "library", "matches")
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, dest.String(), bytes.NewReader(data))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+s.catalog.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Cask-Admin", "true")
	res, err := s.catalog.delegationClient.Do(req)
	if err != nil {
		return out, failure(503, "Save could not be confirmed. Refresh the library before retrying.")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&out) == nil && out.Updated == len(verified) {
			return out, nil
		}
	case 409:
		return out, failure(409, "A title identity conflicts with this change or another review is in progress. Refresh the library before retrying.")
	case 412:
		return out, failure(412, "A local title changed. Reload the library and review your selection again.")
	}
	return out, failure(503, "Could not verify the saved matches. Check the library and configuration mounts.")
}
