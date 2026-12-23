package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxSourceBytes = 32 << 20
const maxRecords = 50000

type arrRecord struct {
	Genres     []string `json:"genres"`
	Added      string   `json:"added"`
	ID         int      `json:"id"`
	Title      string   `json:"title"`
	Year       int      `json:"year"`
	TMDBID     int      `json:"tmdbId"`
	TVDBID     int      `json:"tvdbId"`
	Monitored  bool     `json:"monitored"`
	HasFile    *bool    `json:"hasFile"`
	Statistics *struct {
		EpisodeFileCount *int `json:"episodeFileCount"`
	} `json:"statistics"`
}

func newSourceClient() *http.Client {
	// Credentials are scoped to the configured endpoint. Never follow
	// redirects (including same-host redirects) or inherit a proxy implicitly.
	return &http.Client{
		Timeout:       12 * time.Second,
		Transport:     &http.Transport{MaxIdleConns: 16, MaxIdleConnsPerHost: 2, IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 5 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func inventoryFromSource(ctx context.Context, client *http.Client, source SourceConfig) ([]contract.Item, error) {
	switch source.Kind {
	case "plex":
		return plexInventory(ctx, client, source)
	case "jellyfin", "emby":
		return mediaBrowserInventory(ctx, client, source)
	default:
		return arrInventory(ctx, client, source)
	}
}
func arrInventory(ctx context.Context, client *http.Client, source SourceConfig) ([]contract.Item, error) {
	base, err := url.Parse(source.URL)
	if err != nil {
		return nil, errors.New("invalid configured endpoint")
	}
	resource, kind := "movie", "movie"
	if source.Kind == "sonarr" {
		resource, kind = "series", "series"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.JoinPath("api", "v3", resource).String(), nil)
	if err != nil {
		return nil, errors.New("invalid configured endpoint")
	}
	req.Header.Set("X-Api-Key", source.APIKey)
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("connection failed or timed out")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return nil, errors.New("credentials rejected")
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream returned HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxSourceBytes+1))
	if err != nil || len(body) > maxSourceBytes {
		return nil, errors.New("upstream response exceeded limit or could not be read")
	}
	var records []arrRecord
	if err := json.Unmarshal(body, &records); err != nil || records == nil || len(records) > maxRecords {
		return nil, errors.New("invalid or oversized upstream inventory")
	}
	result := make([]contract.Item, 0, len(records))
	seen := make(map[int]bool, len(records))
	for _, r := range records {
		if r.ID <= 0 || r.Title == "" || len(r.Title) > 1024 || seen[r.ID] {
			return nil, errors.New("upstream inventory contains invalid or duplicate records")
		}
		seen[r.ID] = true
		item := contract.Item{Genres: r.Genres, Recent: recentTime(r.Added), ID: fmt.Sprintf("%s:%d", source.ID, r.ID), SourceID: source.ID, ExternalID: r.ID, Kind: kind, Title: r.Title, Year: r.Year, TMDBID: r.TMDBID, TVDBID: r.TVDBID, Monitored: r.Monitored, FileState: "unknown"}
		if kind == "movie" && r.HasFile != nil {
			n := 0
			if *r.HasFile {
				n = 1
			}
			item.FileCount = &n
		}
		if kind == "series" && r.Statistics != nil && r.Statistics.EpisodeFileCount != nil && *r.Statistics.EpisodeFileCount >= 0 {
			item.FileCount = r.Statistics.EpisodeFileCount
		}
		if item.FileCount != nil {
			if *item.FileCount > 0 {
				item.FileState = "has_files"
			} else {
				item.FileState = "no_files"
			}
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}
