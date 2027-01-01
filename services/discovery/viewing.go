package discovery

import (
	"context"
	"net/http"
	"slices"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

// Keep all progress data in Catalog. Discovery only receives the eligibility
// of these exact file generations. A failed or partial response cannot grant it.
func (s *Service) checkViewing(ctx context.Context, days int, rows []cleanupCandidate) {
	if days == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for batch := range slices.Chunk(rows, 128) {
		var checks []catalog.ViewingCheck
		var items []*cleanupCandidate
		for i := range batch {
			item := &batch[i]
			if !item.Eligible {
				continue
			}
			f := item.pendingCleanup.File
			id := catalog.PlaybackFileID(f.Path, f.Size, f.Modified)
			checks = append(checks, catalog.ViewingCheck{Video: id, Requester: item.Requester, Since: item.changed.UTC().Format(time.RFC3339Nano), Days: days})
			items = append(items, item)
			item.Eligible = false
			item.Reason = "Viewing check unavailable"
		}
		c := s.catalog
		if len(checks) == 0 || c == nil || ctx.Err() != nil {
			continue
		}
		var result []catalog.ViewingDecision
		if c.callDelegation(ctx, c.client, c.target.JoinPath("viewing"), http.MethodPost, checks, &result) != nil || len(result) != len(checks) {
			continue
		}
		for i, d := range result {
			if d.Video != checks[i].Video {
				continue
			}
			if !d.Eligible {
				items[i].Reason = "Viewing requirement not met"
				continue
			}
			items[i].Eligible = true
			items[i].Reason = "Viewing requirement met, pending ownership check"
		}
	}
}
