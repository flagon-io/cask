package notifications

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

var plexSourceID = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")

// If Catalog itself is unavailable we have no observation of Plex. Reject a
// partial or invalid batch before advancing any connection's transition.
func (s *Service) checkPlex(ctx context.Context, client *http.Client, base *url.URL, token string) {
	if token == "" {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("v1", "plex-health").String(), nil)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	var checks []catalog.PlexCheck
	data, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil || len(data) > 16384 || json.Unmarshal(data, &checks) != nil || len(checks) > 8 {
		return
	}
	seen := map[string]bool{}
	for _, v := range checks {
		if !plexSourceID.MatchString(v.SourceID) || seen[v.SourceID] || len(v.Name) > 100 || (v.Status != "connected" && v.Status != "unavailable") || v.Milliseconds < 0 || v.Milliseconds > 60000 {
			return
		}
		seen[v.SourceID] = true
	}
	for _, v := range checks {
		label := "Plex · " + strings.Join(strings.Fields(v.Name), " ")
		if err := s.recordHealth("plex/"+v.SourceID, label, v.Status == "connected", time.Duration(v.Milliseconds)*time.Millisecond); err != nil {
			slog.Warn("could not save Plex check")
		}
	}
}
