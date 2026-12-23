package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const snapshotTTL = 30 * time.Second

type snapshot struct {
	groups  map[int]*titleGroup
	files   map[string]*localVideo
	sources []contract.Source
	items   []contract.Item
	at      time.Time
}
type Service struct {
	historyMu    sync.Mutex
	progressDB   *sql.DB
	library      string
	config       Config
	configPath   string
	generation   uint64
	client       *http.Client
	mu           sync.Mutex
	delegationMu sync.Mutex
	cache        snapshot
	refreshing   chan struct{}
}

func New(cfg Config) (*Service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Service{config: cfg, client: newSourceClient()}, nil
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
			go s.refresh(s.config, s.generation)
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

func (s *Service) refresh(cfg Config, generation uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fresh := s.scanFiles(ctx, cfg, make(map[string]*localVideo))
	s.attachPlayers(ctx, cfg, fresh.items)
	fresh.groups = groupTitles(fresh.items, fresh.sources)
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
	if s.generation == generation {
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
	data, err := s.inventory(ctx)
	if err != nil {
		return contract.Inventory{}, err
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if filter.Limit <= 0 || filter.Limit > 100 {
		filter.Limit = 50
	}
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	items := make([]contract.Item, 0, filter.Limit)
	total := 0
	for i, item := range data.items {
		var group *titleGroup
		if filter.GroupTitles && filter.Player == "" {
			group = data.groups[i]
			if group != nil {
				if i != group.primary {
					continue
				}
				item.OtherSources = group.others
			}
		}
		// Use the server's own row to avoid duplicates from managers and local scans.
		if filter.Player != "" && (item.SourceID != filter.Player || len(item.Players) == 0 || item.Players[0].SourceID != filter.Player) {
			continue
		}
		if filter.Kind != "" && item.Kind != filter.Kind {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(item.Title), q) && (group == nil || !group.matches(q)) {
			continue
		}
		if total >= filter.Offset && len(items) < filter.Limit {
			items = append(items, item)
		}
		total++
	}
	page := contract.Inventory{Sources: data.sources, Items: items, Total: total, Offset: filter.Offset, Limit: filter.Limit, RefreshedAt: data.at.Format(time.RFC3339)}
	if subject != "" && filter.Offset == 0 && q == "" && filter.Kind == "" && filter.Player == "" {
		page.ContinueWatching, err = s.continueWatching(ctx, data, subject)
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
		if q.Get("player") != "" && !validID.MatchString(q.Get("player")) || len(q.Get("query")) > 200 || (kind != "" && kind != "movie" && kind != "series") {
			http.Error(w, "invalid filter", 400)
			return
		}
		page, err := s.pageFor(r.Context(), contract.Filter{GroupTitles: q.Get("group_titles") == "true", Player: q.Get("player"), Query: q.Get("query"), Kind: kind, Offset: offset, Limit: limit}, r.Header.Get("X-Cask-Subject"))
		if err != nil {
			http.Error(w, "inventory unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(page)
	})))
	s.registerPlayback(mux, token)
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
	results := make([]result, len(cfg.Sources))
	var wg sync.WaitGroup
	for i, source := range cfg.Sources {
		wg.Add(1)
		go func() {
			defer wg.Done()
			items, err := inventoryFromSource(ctx, s.client, source)
			status := contract.Source{ID: source.ID, Name: source.Name, Kind: source.Kind, Status: "connected", Records: len(items)}
			if err != nil {
				status.Status = "unavailable"
				status.Message = err.Error()
			}
			results[i] = result{status, items}
		}()
	}
	wg.Wait()
	fresh := snapshot{sources: make([]contract.Source, 0, len(results)), items: []contract.Item{}, at: time.Now().UTC()}
	if s.library != "" {
		src, local := indexLibrary(ctx, s.library, files)
		if src.Status == "connected" {
			fresh.files = files
		}
		if len(local) > 0 || src.Status != "connected" {
			fresh.sources = append(fresh.sources, src)
		}
		fresh.items = append(fresh.items, local...)
	}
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
