package acquisition

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func nonnegative(n *int64) *int64 {
	if n == nil || *n < 0 {
		return nil
	}
	v := *n
	return &v
}

func (s *Service) search(ctx context.Context, c savedConnection, q string, category, limit, offset int) ([]contract.AcquisitionRelease, bool, error) {
	d, def, _ := s.registry.Get(c.Kind)
	driver, ok := d.(adapter.Searcher)
	if !ok {
		return nil, false, fail(400, "Adapter does not support search")
	}
	page, err := s.queryIndexer(ctx, c, driver, manualQuery, indexerRequest{text: q, category: categoryIDs(category, nil), limit: limit, offset: offset})
	if err != nil {
		return nil, false, err
	}
	rows := page.Items
	items := make([]contract.AcquisitionRelease, 0, min(limit, len(rows)))
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Identity == "" || len(r.Identity) > 16384 || !slices.Contains(def.Protocols, r.Protocol) {
			continue
		}
		id := adapter.OpaqueID(c.ID, r.Identity)
		title := adapter.CleanTitle(c.driverConnection(), r.Title)
		if title == "" || seen[id] {
			continue
		}
		seen[id] = true
		categories := []int{}
		for _, v := range r.Categories {
			if v > 0 && v <= 9999999 && !slices.Contains(categories, v) {
				categories = append(categories, v)
				if len(categories) == 32 {
					break
				}
			}
		}
		published := ""
		if t, err := time.Parse(time.RFC3339Nano, r.PublishedAt); err == nil {
			published = t.UTC().Format(time.RFC3339)
		}
		var seeders *int
		if r.Seeders != nil && *r.Seeders >= 0 && *r.Seeders <= 2147483647 {
			v := *r.Seeders
			seeders = &v
		}
		items = append(items, contract.AcquisitionRelease{RSSLastSeen: r.RSSLastSeen, Priority: c.rank(), ID: id, ConnectionID: c.ID, SourceName: c.Name, Protocol: r.Protocol, Title: title, SizeBytes: nonnegative(r.SizeBytes), Seeders: seeders, PublishedAt: published, Categories: categories})
		if len(items) == limit {
			break
		}
	}
	return items, page.More || len(rows) > limit, nil
}
func (s *Service) transfers(ctx context.Context, c savedConnection) ([]contract.AcquisitionTransfer, bool, error) {
	d, def, _ := s.registry.Get(c.Kind)
	driver, ok := d.(adapter.Observer)
	if !ok {
		return nil, false, fail(400, "Adapter does not support transfer observation")
	}
	conn := c.driverConnection()
	goals := s.seedingSettings().Goals
	conn.ObserveTrackers = c.Kind == "deluge" && len(goals) > 0
	rows, truncated, err := driver.Observe(ctx, conn)
	if err != nil {
		return nil, false, err
	}
	limit := 100
	if c.Kind == "deluge" {
		limit = adapter.MaxDelugeTransfers
	}
	items := make([]contract.AcquisitionTransfer, 0, min(limit, len(rows)))
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Identity == "" || len(r.Identity) > 16384 || !slices.Contains(def.Protocols, r.Protocol) {
			continue
		}
		id := adapter.OpaqueID(c.ID, r.Identity)
		title := adapter.CleanTitle(c.driverConnection(), r.Title)
		if title == "" || seen[id] {
			continue
		}
		seen[id] = true
		state := r.Status
		switch state {
		case "queued", "downloading", "paused", "checking", "seeding", "completed", "failed":
		default:
			state = "unknown"
		}
		var progress *float64
		if r.Progress != nil && !math.IsNaN(*r.Progress) && *r.Progress >= 0 && *r.Progress <= 1 {
			v := *r.Progress
			progress = &v
		}
		eta := nonnegative(r.ETASeconds)
		if eta != nil && *eta >= 8640000 {
			eta = nil
		}
		item := contract.AcquisitionTransfer{ID: id, ConnectionID: c.ID, SourceName: c.Name, Protocol: r.Protocol, Title: title, Status: state, Progress: progress, SizeBytes: nonnegative(r.SizeBytes), DownloadBytesPerSecond: nonnegative(r.DownloadBytesPerSecond), ETASeconds: eta}
		item.CanImportDeluge = c.Kind == "deluge" && c.Enabled && progress != nil && *progress == 1 && (state == "seeding" || state == "paused")
		item.CanCrossSeed = s.cross != nil && c.Kind == "deluge" && s.canSubmit(c) && state == "seeding"
		item.Label = adapter.CleanTitle(c.driverConnection(), r.Label)
		item.Category = adapter.CleanTitle(c.driverConnection(), r.Category)
		if c.Kind == adapter.Engine && s.canSubmit(c) {
			if engine, _, _ := s.preview(id); engine != nil {
				item.Buffer = r.Buffer
			}
		}
		if r.Protocol == "torrent" {
			if r.AddedUnix > 0 && r.AddedUnix <= 253402300799 {
				item.AddedAt = time.Unix(r.AddedUnix, 0).UTC().Format(time.RFC3339)
			}
			item.UploadBytesPerSecond = nonnegative(r.UploadBytesPerSecond)
			item.UploadedBytes = nonnegative(r.UploadedBytes)
			item.SeedingSeconds = nonnegative(r.SeedingSeconds)
			switch r.RatioAction {
			case "continue":
				item.RatioAction = r.RatioAction
			case "stop", "pause", "remove":
				item.RatioAction = r.RatioAction
				if v := r.StopRatio; v != nil && *v >= 0 && !math.IsInf(*v, 0) {
					item.StopRatio = v
				}
			}
			if ratio := r.ShareRatio; ratio != nil && *ratio >= 0 && !math.IsInf(*ratio, 0) {
				value := *ratio
				item.ShareRatio = &value
			}
			if conn.ObserveTrackers {
				item.SeedingGoal = seedingProgress(item, r.TrackerOrigins, goals)
			}
		}
		items = append(items, item)
		if len(items) == limit {
			break
		}
	}
	return items, truncated || len(rows) > limit, nil
}
