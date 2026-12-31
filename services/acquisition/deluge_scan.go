package acquisition

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func titlePrefix(title string, wanted map[string]bool) bool {
	words := medianame.Words(title)
	for i, ch := range words {
		if ch == ' ' && wanted[words[:i]] {
			return true
		}
	}
	return wanted[words]
}

// Observe once per client, even when importing many jobs. Only inspect files
// for likely titles on the current page. Sort by stable opaque ID because
// Deluge's live queue ordering can change between reads.
func (s *Service) scanDeluge(ctx context.Context, in contract.DelugeScan) (contract.DelugePage, error) {
	var out contract.DelugePage
	confirming := len(in.Selected) > 0
	if len(in.Selected) > 12 || confirming && (len(in.Titles) > 0 || len(in.RequestTitles) > 0 || in.After != "") || in.After != "" && !receiptKey.MatchString(in.After) {
		return out, fail(400, "Invalid Deluge selection.")
	}
	selected := map[contract.ExistingTransfer]bool{}
	clients := map[string]bool{}
	for _, ref := range in.Selected {
		selected[ref] = true
		clients[ref.ClientID] = true
	}
	connections, _ := s.selectConnections(func(c savedConnection) bool {
		return c.Kind == "deluge" && (clients[c.ID] || len(in.RequestTitles) > 0 || len(in.Titles[c.binding()]) > 0)
	})
	type hit struct {
		ref         contract.ExistingTransfer
		c           savedConnection
		title, hash string
	}
	var hits []hit
	for _, c := range connections {
		driver, _, _ := s.registry.Get(c.Kind)
		reader, ok := driver.(adapter.Observer)
		if !ok {
			out.Unavailable++
			continue
		}
		lookup, cancel := context.WithTimeout(ctx, sourceTimeout)
		rows, truncated, err := reader.Observe(lookup, c.driverConnection())
		cancel()
		if err != nil {
			out.Unavailable++
			continue
		}
		out.Observed++
		out.Truncated = out.Truncated || truncated
		wanted := map[string]bool{}
		for _, title := range slices.Concat(in.RequestTitles, in.Titles[c.binding()]) {
			if title != "" {
				wanted[title] = true
			}
		}
		for _, row := range rows {
			if row.Progress == nil || *row.Progress != 1 || (row.Status != "seeding" && row.Status != "paused") {
				continue
			}
			out.Complete++
			ref := contract.ExistingTransfer{ClientID: c.ID, TransferID: adapter.OpaqueID(c.ID, row.Identity)}
			if ref.TransferID <= in.After || confirming && !selected[ref] {
				continue
			}
			title := adapter.CleanTitle(c.driverConnection(), row.Title)
			if !confirming && !titlePrefix(title, wanted) {
				continue
			}
			hits = append(hits, hit{ref, c, title, row.Identity})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int { return strings.Compare(a.ref.TransferID, b.ref.TransferID) })
	if !confirming && len(hits) > 6 {
		hits = hits[:6]
		out.Next = hits[len(hits)-1].ref.TransferID
	}
	if confirming && len(hits) != len(selected) {
		return out, fail(409, "A selected Deluge transfer changed.")
	}
	candidates := make([]contract.DelugeSource, len(hits))
	var wg sync.WaitGroup
	for worker := 0; worker < min(3, len(hits)); worker++ {
		wg.Go(func() {
			for i := worker; i < len(hits) && ctx.Err() == nil; i += 3 {
				item := hits[i]
				snap, err := s.delugeSnapshot(ctx, item.c, item.hash)
				if err == nil {
					candidates[i] = contract.DelugeSource{ExistingTransfer: item.ref, Client: item.c.Name, Title: item.title, Snapshot: snap}
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	for _, v := range candidates {
		if v.ClientID == "" {
			if confirming {
				return out, fail(409, "Cannot verify the selected Deluge transfer.")
			}
			out.Skipped++
			continue
		}
		out.Sources = append(out.Sources, v)
	}
	return out, nil
}
