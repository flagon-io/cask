package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const snapshotTTL = 30 * time.Second

type snapshot struct {
	comparison    func() []comparisonSet
	subtitleIndex func() []contract.SubtitleVideo
	indexes       *browseIndexes
	posters       map[string]posterTarget
	groups        map[int]*titleGroup
	files         map[string]*localVideo
	sources       []contract.Source
	items         []contract.Item
	at            time.Time
}
type Service struct {
	transferEndpoint    string
	restricted          *restrictedCatalog
	videoIndexMu        sync.Mutex
	videoSummary        atomic.Pointer[contract.VideoScan]
	videoScanning       atomic.Bool
	videoStreamsMu      sync.Mutex
	videoReschedule     chan struct{}
	videoWatchStatus    string
	collectionMu        sync.Mutex
	collectionDownloads string
	matches             map[string]savedMatch
	matchMu             sync.Mutex
	historyMu           sync.Mutex
	subtitleDownloadMu  sync.Mutex
	progressDB          *sql.DB
	library             string
	config              Config
	configPath          string
	generation          uint64
	publications        uint64
	client              *http.Client
	mu                  sync.Mutex
	delegationMu        sync.Mutex
	managersReadOnly    bool
	cache               snapshot
	refreshing          chan struct{}
}

func New(cfg Config) (*Service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Service{config: cfg, client: newSourceClient(), videoReschedule: make(chan struct{}, 1)}, nil
}

// snapshot waits on a single bounded refresh, and allows callers to cancel
// their own wait independently. A failed source is reported, never silently
// treated as an empty healthy library.
func (s *Service) inventory(ctx context.Context) (snapshot, error) {
	for {
		s.mu.Lock()
		if !s.cache.at.IsZero() && time.Since(s.cache.at) < snapshotTTL {
			cached := s.cache
			s.mu.Unlock()
			return cached, nil
		}
		if s.refreshing == nil {
			s.refreshing = make(chan struct{})
			go s.refresh(s.config, s.generation, s.publications)
		}
		ready := s.refreshing
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return snapshot{}, ctx.Err()
		case <-ready:
		}
	}
}

func (s *Service) refresh(cfg Config, generation, publications uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	fresh := s.scanFiles(ctx, cfg, make(map[string]*localVideo))
	if err := s.matchRenamedSubtitles(ctx, fresh); err != nil && ctx.Err() == nil {
		slog.Warn("Could not reconcile renamed subtitle tracks. Will retry on the next library scan.")
	}
	fresh.subtitleIndex = sync.OnceValue(func() []contract.SubtitleVideo { return indexSubtitles(fresh.items, fresh.files) })
	linkSharedPlayers(s.library, fresh)
	s.attachPlayers(ctx, cfg, fresh.items)
	fresh.indexes = &browseIndexes{}
	fresh.posters = indexPosters(fresh.items)
	fresh.groups = groupTitles(fresh.items, fresh.sources)
	fresh.comparison = sync.OnceValue(func() []comparisonSet { return compareSources(fresh) })
	available := map[string]bool{}
	for _, v := range fresh.items {
		for _, link := range v.Players {
			available[link.SourceID] = true
		}
	}
	for i, src := range fresh.sources {
		fresh.sources[i].HasPlayer = available[src.ID]
	}
	s.mu.Lock()
	if s.generation == generation && s.publications == publications {
		s.cache = fresh
	}
	close(s.refreshing)
	s.refreshing = nil
	s.mu.Unlock()
}

func (s *Service) Page(ctx context.Context, filter contract.Filter) (contract.Inventory, error) {
	return s.pageFor(ctx, filter, "")
}

func (s *Service) pageFor(ctx context.Context, filter contract.Filter, subject string) (contract.Inventory, error) {
	return s.pageWindow(ctx, filter, subject, nil)
}
func (s *Service) pageWindow(ctx context.Context, filter contract.Filter, subject string, pager *paging.Pager) (contract.Inventory, error) {
	scan := s.videoSummary.Load()
	data, err := s.browseInventory(ctx)
	if err != nil {
		return contract.Inventory{}, err
	}
	if filter.MatchState != "" {
		filter.GroupTitles = false
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 50
	}
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	itemAt := func(i int) contract.Item {
		item := data.items[i]
		if filter.GroupTitles && filter.Player == "" && data.groups[i] != nil {
			return data.groups[i].project(item)
		}
		return item
	}
	index := data.indexes.lookup(data, filter, q, itemAt)
	hits := index.hits
	total := len(hits)
	items := make([]contract.Item, 0, filter.Limit)
	start, end := pager.Window(total, filter.Offset, filter.Limit, filter.Sort == "title_desc", func(i int) paging.Key {
		v := itemAt(hits[i])
		key := paging.Key{Name: strings.ToLower(v.Title), ID: v.ID}
		switch filter.Sort {
		case "year_desc":
			key.Rank = ^int64(v.Year)
		case "year_asc":
			key.Rank = int64(v.Year)
			if v.Year <= 0 {
				key.Rank = 1 << 62
			}
		case "added":
			key.Rank = ^v.Added
		case "recent":
			key.Rank = ^v.Recent
		}
		return key
	})
	for _, i := range hits[start:end] {
		items = append(items, itemAt(i))
	}
	page := contract.Inventory{LocalLibrary: s.library != "", Sources: data.sources, Items: items, Total: total, Offset: start, Limit: filter.Limit, RefreshedAt: data.at.Format(time.RFC3339)}
	if scan != nil {
		page.VideoScan = scan.LastScan
	}
	page.Genres = index.genres
	if subject != "" && filter.MatchState == "" && filter.Genre == "" && start == 0 && q == "" && filter.Kind == "" && filter.Player == "" {
		page.ContinueWatching, page.ViewingHistory, err = s.continueWatching(ctx, data, subject)
		page.HistoryUnavailable = err != nil
	}
	return page, nil
}

func (s *Service) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"service": "catalog", "status": "ok"})
	})
	mux.Handle("GET /v1/plex-health", auth.RequireService(token, http.HandlerFunc(s.plexHealth)))
	mux.Handle("GET /v1/video-scan", auth.RequireService(token, http.HandlerFunc(s.serveVideoScan)))
	mux.Handle("GET /v1/inventory", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		offset, limit := 0, 50
		var err error
		if value := q.Get("offset"); value != "" {
			offset, err = strconv.Atoi(value)
			if err != nil || offset < 0 {
				http.Error(w, "invalid offset", 400)
				return
			}
		}
		if value := q.Get("limit"); value != "" {
			limit, err = strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 100 {
				http.Error(w, "invalid limit", 400)
				return
			}
		}
		kind := q.Get("kind")
		switch q.Get("match_state") {
		case "", "unmatched", "manual", "metadata":
		default:
			http.Error(w, "invalid match filter", 400)
			return
		}
		switch q.Get("sort") {
		case "", "title_desc", "year_desc", "year_asc", "recent", "added":
		default:
			http.Error(w, "invalid sort", 400)
			return
		}
		if len(q.Get("genre")) > 100 || q.Get("player") != "" && !validID.MatchString(q.Get("player")) || len(q.Get("query")) > 200 || (kind != "" && kind != "movie" && kind != "series") {
			http.Error(w, "invalid filter", 400)
			return
		}
		pager, e := paging.New(w, r, token, r.Header.Get("X-Cask-Viewer")+"|"+r.Header.Get("X-Cask-Subject"))
		if e != nil {
			http.Error(w, e.Error(), 422)
			return
		}
		page, err := s.pageWindow(r.Context(), contract.Filter{MatchState: q.Get("match_state"), Sort: q.Get("sort"), Genre: q.Get("genre"), GroupTitles: q.Get("group_titles") == "true", Player: q.Get("player"), Query: q.Get("query"), Kind: kind, Offset: offset, Limit: limit}, r.Header.Get("X-Cask-Subject"), pager)
		if err != nil {
			http.Error(w, "inventory unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(page)
	})))
	for _, method := range []string{"GET", "PUT"} {
		mux.Handle(method+" /v1/library-rules", auth.RequireService(token, http.HandlerFunc(s.serveLibraryRules)))
		mux.Handle(method+" /v1/household-rules", auth.RequireService(token, http.HandlerFunc(s.serveLibraryRules)))
	}
	mux.Handle("GET /v1/posters/{id}", auth.RequireService(token, http.HandlerFunc(s.servePoster)))
	mux.Handle("GET /v1/comparison", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.serveComparison(w, r, token)
	})))
	for _, method := range []string{"GET", "POST"} {
		mux.Handle(method+" /v1/video-index", auth.RequireService(token, http.HandlerFunc(s.serveVideoIndex)))
		mux.Handle(method+" /v1/collections", auth.RequireService(token, http.HandlerFunc(s.serveCollection)))
	}
	mux.Handle("POST /v1/video-index/streams", auth.RequireService(token, http.HandlerFunc(s.serveVideoIndex)))
	mux.Handle("PUT /v1/video-index", auth.RequireService(token, http.HandlerFunc(s.serveVideoIndex)))
	mux.Handle("POST /v1/collections/completed", auth.RequireService(token, http.HandlerFunc(s.serveCompletedShelf)))
	mux.Handle("GET /v1/collections/target", auth.RequireService(token, http.HandlerFunc(s.serveShelfTarget)))
	mux.Handle("POST /v1/collections/inbox", auth.RequireService(token, http.HandlerFunc(s.serveCollectionInbox)))
	mux.Handle("PUT /v1/collections/watches", auth.RequireService(token, http.HandlerFunc(s.serveWatches)))
	mux.Handle("POST /v1/comparison/sonarr-episodes", auth.RequireService(token, http.HandlerFunc(s.verifySonarrEpisodes)))
	mux.Handle("POST /v1/comparison/wanted", auth.RequireService(token, http.HandlerFunc(s.verifyWanted)))
	mux.Handle("GET /v1/comparison/quality-profiles", auth.RequireService(token, http.HandlerFunc(s.serveManagerQuality)))
	mux.Handle("GET /v1/comparison/episodes", auth.RequireService(token, http.HandlerFunc(s.serveEpisodeComparison)))
	s.registerRestricted(mux, token)
	s.registerMatches(mux, token)
	s.registerPlayback(mux, token)
	s.registerViewing(mux, token)
	s.registerTransferProgress(mux, token)
	s.registerTransferConversion(mux, token)
	s.registerConnections(mux, token)
	s.registerAvailability(mux, token)
	s.registerDelegation(mux, token)
	return mux
}

func (s *Service) scan(ctx context.Context, cfg Config) snapshot {
	return s.scanFiles(ctx, cfg, nil)
}
func (s *Service) scanFiles(ctx context.Context, cfg Config, files map[string]*localVideo) snapshot {
	type result struct {
		source contract.Source
		items  []contract.Item
	}
	remote, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	results := make([]result, len(cfg.Sources))
	var wg sync.WaitGroup
	for i, source := range cfg.Sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := inventoryFromSource(remote, s.client, source)
			status := contract.Source{ID: source.ID, Name: source.Name, Kind: source.Kind, Status: "connected", Records: len(items)}
			if err != nil {
				status.Status = "unavailable"
				status.Message = err.Error()
			}
			results[i] = result{status, items}
		}()
	}
	fresh := snapshot{sources: make([]contract.Source, 0, len(results)), items: []contract.Item{}}
	if s.library != "" {
		src, local := indexLibrary(ctx, s.library, files)
		if src.Status == "connected" || len(local) > 0 {
			s.applyMatches(local, files)
			fresh.files = files
		} else if files != nil {
			// Only browse/playback may reuse the last snapshot. Authoritative
			// scans pass nil and must never use cached ownership evidence.
			local, fresh.files = s.lastLocal()
			if len(local) > 0 {
				src.Records = len(local)
				src.Message = "Showing the last library scan. Check the mount and permissions."
			}
		}
		if len(local) > 0 || src.Status != "connected" {
			fresh.sources = append(fresh.sources, src)
		}
		fresh.items = append(fresh.items, local...)
	}
	wg.Wait()
	fresh.at = time.Now().UTC()
	for _, r := range results {
		fresh.sources = append(fresh.sources, r.source)
		fresh.items = append(fresh.items, r.items...)
	}
	sort.Slice(fresh.items, func(i, j int) bool {
		a, b := strings.ToLower(fresh.items[i].Title), strings.ToLower(fresh.items[j].Title)
		if a == b {
			return fresh.items[i].ID < fresh.items[j].ID
		}
		return a < b
	})
	return fresh
}

// Reuse a bounded number of matching index lists for this immutable snapshot.
// Neither viewer history nor cursor positions belong in this shared cache.
type browseIndexes struct {
	mu      sync.Mutex
	entries []browseIndex
}
type browseIndex struct {
	filter contract.Filter
	hits   []int
	genres []string
}

func (cache *browseIndexes) lookup(data snapshot, filter contract.Filter, q string, itemAt func(int) contract.Item) browseIndex {
	filter.Offset, filter.Limit = 0, 0
	if cache != nil {
		cache.mu.Lock()
		for _, entry := range cache.entries {
			if entry.filter == filter {
				cache.mu.Unlock()
				return entry
			}
		}
		cache.mu.Unlock()
	}
	var hits []int
	genres := map[string]string{}
	for i, item := range data.items {
		if filter.MatchState == "metadata" {
			if item.MetadataToken == "" {
				continue
			}
		} else if filter.MatchState != "" && (item.MatchToken == "" || (filter.MatchState == "manual") != (item.LocalTitle != "")) {
			continue
		}
		var group *titleGroup
		if filter.GroupTitles && filter.Player == "" {
			group = data.groups[i]
			if group != nil {
				if i != group.primary {
					continue
				}
				item = group.project(item)
			}
		}
		// Manager registration dates do not mean a file was added.
		if filter.Sort == "added" && item.Added <= 0 {
			continue
		}
		// Use the server's own row to avoid duplicates from managers and local scans.
		if filter.Player != "" && (item.SourceID != filter.Player || len(item.Players) == 0 || item.Players[0].SourceID != filter.Player) {
			continue
		}
		if filter.Kind != "" && item.Kind != filter.Kind {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(item.Title), q) && !strings.Contains(strings.ToLower(item.LocalTitle), q) && (group == nil || !group.matches(q)) {
			continue
		}
		for _, genre := range item.Genres {
			if len(genres) < 256 {
				genres[strings.ToLower(genre)] = genre
			}
		}
		if filter.Genre != "" && !hasGenre(item.Genres, filter.Genre) {
			continue
		}
		hits = append(hits, i)
	}
	if filter.Sort != "" {
		if filter.Sort == "title_desc" {
			slices.Reverse(hits)
		} else {
			sort.SliceStable(hits, func(i, j int) bool {
				a, b := itemAt(hits[i]), itemAt(hits[j])
				if filter.Sort == "added" {
					return a.Added > b.Added
				}
				if filter.Sort == "recent" {
					return a.Recent > b.Recent
				}
				if filter.Sort == "year_asc" {
					return a.Year > 0 && (b.Year <= 0 || a.Year < b.Year)
				}
				return a.Year > b.Year
			})
		}
	}

	index := browseIndex{filter: filter, hits: hits}
	for _, genre := range genres {
		index.genres = append(index.genres, genre)
	}
	sort.Strings(index.genres)
	if cache != nil {
		cache.mu.Lock()
		if len(cache.entries) == 4 {
			cache.entries = slices.Delete(cache.entries, 0, 1)
		}
		cache.entries = append(cache.entries, index)
		cache.mu.Unlock()
	}
	return index
}
