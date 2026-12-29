package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
)

// Only successfully parsed, normalized releases enter this private store.
// Enclosure URLs can be signed. Never put them in health, API replies or logs.
const rssHistoryLimit = 10000
const rssSnapshotBytes = 12 << 20

type rssSnapshot struct {
	Binding string     `json:"binding"`
	Entries []rssEntry `json:"entries"`
}

type rssEntry struct {
	Identity  string    `json:"identity"`
	Title     string    `json:"title"`
	Hash      string    `json:"hash,omitempty"`
	Enclosure string    `json:"enclosure,omitempty"`
	Published string    `json:"published,omitempty"`
	Seen      time.Time `json:"seen"`
	Size      int64     `json:"size"`
	Seeders   int       `json:"seeders"`
	TMDB      int       `json:"tmdb,omitempty"`
}

func (s *Service) rssPath(id string) string { return s.path + ".rss-" + id }

// Caller holds mu. An old response cannot recreate history after a change.
func (s *Service) clearRSSLocked(id string) {
	s.rssMu.Lock()
	defer s.rssMu.Unlock()
	delete(s.rssHistory, id)
	if s.path != "" {
		_ = os.Remove(s.rssPath(id))
	}
}

func (s *Service) readRSS(c savedConnection) (rssSnapshot, error) {
	if h, ok := s.rssHistory[c.ID]; ok {
		return h, nil
	}
	var h rssSnapshot
	if s.path == "" {
		return h, nil
	}
	f, err := os.Open(s.rssPath(c.ID))
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, fail(503, "Cannot read RSS history")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, rssSnapshotBytes+1))
	if err != nil || len(raw) > rssSnapshotBytes || json.Unmarshal(raw, &h) != nil || len(h.Entries) > rssHistoryLimit {
		return rssSnapshot{}, fail(503, "Cannot read RSS history. Disable history and save the source to reset it.")
	}
	return h, nil
}

func (s *Service) saveRSS(c savedConnection, h rssSnapshot) error {
	if s.path != "" {
		data, err := json.Marshal(h)
		if err != nil || len(data) > rssSnapshotBytes || writeSnapshot(s.rssPath(c.ID), data) != nil {
			return fail(503, "Could not save RSS history")
		}
	}
	if s.rssHistory == nil {
		s.rssHistory = make(map[string]rssSnapshot)
	}
	s.rssHistory[c.ID] = h
	return nil
}

func (s *Service) rssPage(ctx context.Context, c savedConnection, req indexerRequest) (adapter.SearchPage, error) {
	var empty adapter.SearchPage
	d, _, _ := s.registry.Get(c.Kind)
	reader, ok := d.(adapter.PagedSearcher)
	if !ok || c.Kind != adapter.TorrentRSS || req.limit < 1 || req.offset < 0 || len(req.category) > 0 || req.tv != nil {
		return empty, fail(400, "Invalid direct feed request")
	}
	// The caller reserved a query. Never serve a saved result on a failed
	// refresh or send an archived release through the announcement reader.
	page, err := reader.Page(ctx, c.driverConnection(), "", nil, nil, adapter.RSSFeedLimit, 0)
	if err != nil {
		return empty, err
	}
	if page.More || len(page.Items) > adapter.RSSFeedLimit {
		return empty, fail(503, "Incomplete RSS feed")
	}
	items, err := s.rememberRSS(ctx, c, page.Items, req.text != "", time.Now().UTC())
	if err != nil {
		return empty, err
	}
	return adapter.FilterRSS(items, req.text, req.limit, req.offset), nil
}

func (s *Service) rememberRSS(ctx context.Context, c savedConnection, live []adapter.Release, search bool, now time.Time) ([]adapter.Release, error) {
	binding := c.binding()
	s.mu.Lock()
	active := false
	for _, saved := range s.state.Connections {
		if saved.ID == c.ID && saved.Enabled && saved.RSSHistoryDays > 0 && saved.binding() == binding {
			active = true
			break
		}
	}
	if !active {
		s.mu.Unlock()
		return nil, fail(409, "RSS source changed")
	}
	s.rssMu.Lock()
	s.mu.Unlock()
	defer s.rssMu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	old, err := s.readRSS(c)
	if err != nil {
		return nil, err
	}
	if old.Binding != binding {
		old = rssSnapshot{}
	}
	// Coalesce repeated polls of the same feed (including successive pages)
	// within a minute. Live changes still take effect immediately.
	seenAt := now.UTC().Truncate(time.Minute)
	next := rssSnapshot{Binding: binding}
	seen := make(map[string]bool)
	links := make(map[string]bool)
	// Bound disk and memory even if a feed has very long signed URLs.
	remaining := rssSnapshotBytes - 1024
	add := func(e rssEntry) bool {
		if len(next.Entries) >= rssHistoryLimit {
			return false
		}
		raw, err := json.Marshal(e)
		if err != nil || len(raw)+1 > remaining {
			return false
		}
		remaining -= len(raw) + 1
		next.Entries = append(next.Entries, e)
		return true
	}
	driver := c.driverConnection()
	for _, r := range live {
		// A live update supersedes stale metadata even with zero seeders or
		// a changed content identity behind the same enclosure.
		seen[r.Identity] = true
		if r.TorrentURL != "" {
			links[r.TorrentURL] = true
		}
		if r.SizeBytes == nil || *r.SizeBytes < 1 || r.Seeders == nil || *r.Seeders < 1 || r.TMDBID < 0 || r.Title == "" || adapter.CleanTitle(driver, r.Title) != r.Title {
			continue
		}
		hash := r.InfoHash
		if hash == "" {
			hash = adapter.MagnetHash(r.Magnet)
		}
		add(rssEntry{Identity: r.Identity, Title: r.Title, Hash: hash, Enclosure: r.TorrentURL, Published: r.PublishedAt, Seen: seenAt, Size: *r.SizeBytes, Seeders: *r.Seeders, TMDB: r.TMDBID})
	}
	cutoff := now.Add(-time.Duration(c.RSSHistoryDays) * 24 * time.Hour)
	items := live
	for _, e := range old.Entries {
		if seen[e.Identity] || links[e.Enclosure] || !e.Seen.After(cutoff) || e.Seen.After(now) || e.Size < 1 || e.Seeders < 1 || e.TMDB < 0 || e.Title == "" || adapter.CleanTitle(driver, e.Title) != e.Title {
			continue
		}
		r := adapter.Release{Protocol: "torrent", Title: e.Title, Identity: e.Identity, InfoHash: e.Hash, TorrentURL: e.Enclosure, PublishedAt: e.Published, SizeBytes: &e.Size, Seeders: &e.Seeders, TMDBID: e.TMDB, RSSLastSeen: e.Seen.UTC().Format(time.RFC3339)}
		if e.Hash != "" {
			magnet := "magnet:?xt=urn:btih:" + e.Hash
			if e.Identity != e.Hash || adapter.MagnetHash(magnet) != e.Hash {
				continue
			}
			if e.Enclosure == "" {
				if c.PrivateTrackerOrigin != "" {
					continue
				}
				r.Magnet = magnet
			}
		} else if e.Enclosure == "" || len(e.Identity) != 64 || c.PrivateTrackerOrigin != "" && !c.InspectPrivateEnclosures {
			continue
		}
		if e.Enclosure != "" && !adapter.ValidRSSEnclosure(driver, e.Enclosure, e.Hash == "") {
			continue
		}
		if !add(e) {
			continue
		}
		seen[e.Identity] = true
		if e.Enclosure != "" {
			links[e.Enclosure] = true
		}
		if search {
			items = append(items, r)
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if old.Binding == binding && slices.Equal(old.Entries, next.Entries) {
		return items, nil
	}
	if err := s.saveRSS(c, next); err != nil {
		return nil, err
	}
	return items, nil
}
