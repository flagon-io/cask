package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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

type delugeHit struct {
	ref         contract.ExistingTransfer
	c           savedConnection
	title, hash string
}

// Observe once per client, even when importing many jobs. Only inspect files
// for likely titles on the current page. Sort by stable opaque ID because
// Deluge's live queue ordering can change between reads.
func (s *Service) scanDeluge(ctx context.Context, in contract.DelugeScan) (contract.DelugePage, error) {
	var out contract.DelugePage
	confirming := len(in.Selected) > 0
	if in.Watch && (len(in.Titles) != 1 || len(in.RequestTitles) > 0 || confirming) {
		return out, fail(400, "Select one Deluge queue for a watch.")
	}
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
	var hits []delugeHit
	for _, c := range connections {
		driver, _, _ := s.registry.Get(c.Kind)
		reader, ok := driver.(adapter.DelugeQueueReader)
		if !ok {
			out.Unavailable++
			continue
		}
		lookup, cancel := context.WithTimeout(ctx, sourceTimeout)
		rows, err := reader.CompletedQueue(lookup, c.driverConnection())
		cancel()
		if err != nil {
			out.Unavailable++
			continue
		}
		out.Observed++
		wanted := map[string]bool{}
		for _, title := range slices.Concat(in.RequestTitles, in.Titles[c.binding()]) {
			if title != "" {
				wanted[title] = true
			}
		}
		for hash, name := range rows {
			out.Complete++
			ref := contract.ExistingTransfer{ClientID: c.ID, TransferID: adapter.OpaqueID(c.ID, hash)}
			if !in.Watch && ref.TransferID <= in.After || confirming && !selected[ref] {
				continue
			}
			title := adapter.CleanTitle(c.driverConnection(), name)
			if !confirming && !titlePrefix(title, wanted) {
				continue
			}
			hits = append(hits, delugeHit{ref, c, title, hash})
		}
	}
	slices.SortFunc(hits, func(a, b delugeHit) int { return strings.Compare(a.ref.TransferID, b.ref.TransferID) })
	if in.Watch {
		return s.watchPage(ctx, out, hits, in.After)
	}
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
	// As for watches, never split a torrent's file list across pages.
	// A confirmation is atomic. Refuse oversized batches in full.
	size := 0
	for i, v := range candidates {
		if v.ClientID == "" {
			if confirming {
				return out, fail(409, "Cannot verify the selected Deluge transfer.")
			}
			out.Skipped++
			continue
		}
		data, err := json.Marshal(v)
		if err != nil || len(data) > 1<<20 {
			if confirming {
				return out, fail(409, "Cannot verify this transfer.")
			}
			out.Skipped++
			continue
		}
		size += len(data)
		if size > 1536<<10 {
			if confirming {
				return out, fail(409, "Select fewer transfers at a time.")
			}
			out.Next = hits[i-1].ref.TransferID
			break
		}
		out.Sources = append(out.Sources, v)
	}
	return out, nil
}

// Each page is tied to the complete sorted set of matching transfers.
// A new torrent sorting before the cursor must not escape duplicate checks.
func (s *Service) watchPage(ctx context.Context, out contract.DelugePage, hits []delugeHit, after string) (contract.DelugePage, error) {
	if out.Observed != 1 || out.Unavailable != 0 {
		return out, nil
	}
	digest := sha256.New()
	start := 0
	for i, h := range hits {
		fmt.Fprintf(digest, "%s\x00%s\x00", h.ref.TransferID, h.title)
		if h.ref.TransferID == after {
			start = i + 1
		}
	}
	if after != "" && start == 0 {
		return out, fail(409, "Deluge queue changed during inspection.")
	}
	out.QueueKey = fmt.Sprintf("%x", digest.Sum(nil))
	hits = hits[start:]
	if len(hits) == 0 {
		return out, nil
	}
	c := hits[0].c
	driver, _, _ := s.registry.Get(c.Kind)
	reader, ok := driver.(adapter.DelugeQueueReader)
	if !ok {
		return out, fail(409, "Check the selected Deluge connection.")
	}
	batch := hits[:min(len(hits), adapter.DelugeBatchSize)]
	hashes := make([]string, len(batch))
	for i, h := range batch {
		hashes[i] = h.hash
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	files, err := reader.SelectedBatch(ctx, c.driverConnection(), hashes)
	current, exists := s.connection(c.ID)
	if err != nil || !exists || !current.Enabled || current.Revision != c.Revision || current.binding() != c.binding() {
		return out, fail(409, "Cannot verify the completed transfers.")
	}
	// Stay below the private service's 2 MiB response limit even for long
	// paths. Any deferred pack is checked on the next page.
	size := 0
	for _, h := range batch {
		snap, err := delugeVideoSnapshot(c, delugeLookup(c, h.hash), mappedTransfer(c, files[h.hash]))
		if err != nil {
			return out, err
		}
		row := contract.DelugeSource{ExistingTransfer: h.ref, Snapshot: snap}
		data, err := json.Marshal(row)
		if err != nil || len(data) > 1<<20 {
			return out, fail(409, "Cannot inspect this transfer.")
		}
		size += len(data)
		if size > 1536<<10 {
			break
		}
		out.Sources = append(out.Sources, row)
	}
	if len(out.Sources) < len(hits) {
		out.Next = out.Sources[len(out.Sources)-1].TransferID
	}
	return out, nil
}
