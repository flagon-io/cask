package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const serverPageSize = 500
const maxServerPages = 500

var plexKey = regexp.MustCompile(`^[0-9]{1,20}$`)
var jellyfinID = regexp.MustCompile(`^(?:[a-fA-F0-9]{32}|[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12})$`)

// Only fixed adapter-owned paths are used. No credentials in query strings,
// never follow response-supplied links or redirects, and never expose upstream
// response bodies (which may contain private paths, tokens or other metadata).
func serverGET(ctx context.Context, client *http.Client, source SourceConfig, target *url.URL, offset *int, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return errors.New("invalid configured endpoint")
	}
	req.Header.Set("Accept", "application/json")
	serverHeaders(req, source, offset)
	res, err := client.Do(req)
	if err != nil {
		return errors.New("connection failed or timed out")
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return errors.New("credentials rejected")
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("upstream returned HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxSourceBytes+1))
	if err != nil || len(b) > maxSourceBytes || json.Unmarshal(b, out) != nil {
		return errors.New("invalid or oversized media server response")
	}
	return nil
}
func serverHeaders(req *http.Request, source SourceConfig, offset *int) {
	switch source.Kind {
	case "plex":
		req.Header.Set("X-Plex-Token", source.APIKey)
		req.Header.Set("X-Plex-Product", "Cask")
		req.Header.Set("X-Plex-Client-Identifier", "cask-catalog")
		if offset != nil {
			req.Header.Set("X-Plex-Container-Start", strconv.Itoa(*offset))
			req.Header.Set("X-Plex-Container-Size", strconv.Itoa(serverPageSize))
		}
	case "emby":
		req.Header.Set("X-Emby-Token", source.APIKey)
	case "jellyfin":
		req.Header.Set("Authorization", `MediaBrowser Token="`+source.APIKey+`"`)
	}
}
func positiveID(s string) int {
	n, e := strconv.Atoi(s)
	if e != nil || n < 1 || n > 2147483647 {
		return 0
	}
	return n
}
func validTitle(s string) bool { return strings.TrimSpace(s) != "" && len(s) <= 1024 }
func serverItem(source SourceConfig, id, kind, title string, year, tmdb, tvdb int) contract.Item {
	return contract.Item{ID: source.ID + ":" + id, SourceID: source.ID, SourceRecordID: id, Kind: kind, Title: title, Year: year, TMDBID: tmdb, TVDBID: tvdb, FileState: "unknown"}
}

type plexDirectory struct {
	Key  string `json:"key"`
	Type string `json:"type"`
}
type plexRecord struct {
	Media []struct {
		Parts []struct {
			File string `json:"file"`
		} `json:"Part"`
	} `json:"Media"`
	Locations []struct {
		Path string `json:"path"`
	} `json:"Location"`
	Edition string `json:"editionTitle"`
	AddedAt int64  `json:"addedAt"`
	Genres  []struct {
		Tag string `json:"tag"`
	} `json:"Genre"`
	Key        string `json:"ratingKey"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	LegacyGUID string `json:"guid"`
	GUIDs      []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	LeafCount *int `json:"leafCount"`
}

func plexIDs(record plexRecord) (int, int) {
	var tmdb, tvdb int
	conflictTMDB, conflictTVDB := false, false
	for _, guid := range record.GUIDs {
		switch {
		case strings.HasPrefix(guid.ID, "tmdb://"):
			n := positiveID(strings.TrimPrefix(guid.ID, "tmdb://"))
			if n == 0 {
				continue
			}
			if tmdb != 0 && tmdb != n {
				conflictTMDB = true
			}
			tmdb = n
		case strings.HasPrefix(guid.ID, "tvdb://"):
			n := positiveID(strings.TrimPrefix(guid.ID, "tvdb://"))
			if n == 0 {
				continue
			}
			if tvdb != 0 && tvdb != n {
				conflictTVDB = true
			}
			tvdb = n
		}
	}
	legacy := strings.SplitN(record.LegacyGUID, "?", 2)[0]
	if tmdb == 0 && strings.HasPrefix(legacy, "com.plexapp.agents.themoviedb://") {
		tmdb = positiveID(strings.TrimPrefix(legacy, "com.plexapp.agents.themoviedb://"))
	}
	if tvdb == 0 && strings.HasPrefix(legacy, "com.plexapp.agents.thetvdb://") {
		tvdb = positiveID(strings.TrimPrefix(legacy, "com.plexapp.agents.thetvdb://"))
	}
	if conflictTMDB {
		tmdb = 0
	}
	if conflictTVDB {
		tvdb = 0
	}
	return tmdb, tvdb
}
func plexSections(ctx context.Context, client *http.Client, source SourceConfig, base *url.URL) ([]plexDirectory, error) {
	var root struct {
		Container *struct {
			Size *int            `json:"size"`
			Dirs []plexDirectory `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := serverGET(ctx, client, source, base.JoinPath("library", "sections"), nil, &root); err != nil {
		return nil, err
	}
	if root.Container == nil || root.Container.Size == nil || *root.Container.Size != len(root.Container.Dirs) || len(root.Container.Dirs) > 256 {
		return nil, errors.New("invalid library sections")
	}
	return root.Container.Dirs, nil
}

func plexInventory(ctx context.Context, client *http.Client, source SourceConfig) ([]contract.Item, error) {
	base, err := url.Parse(source.URL)
	if err != nil {
		return nil, errors.New("invalid configured endpoint")
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	dirs, err := plexSections(probe, client, source, base)
	cancel()
	if err != nil {
		return nil, err
	}
	result := []contract.Item{}
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir.Type != "movie" && dir.Type != "show" {
			continue
		}
		if !plexKey.MatchString(dir.Key) {
			return nil, errors.New("invalid Plex section ID")
		}
		kind, typ := "movie", "1"
		if dir.Type == "show" {
			kind, typ = "series", "2"
		}
		target := base.JoinPath("library", "sections", dir.Key, "all")
		q := target.Query()
		q.Set("type", typ)
		q.Set("includeGuids", "1")
		target.RawQuery = q.Encode()
		offset := 0
		for page := 0; ; page++ {
			if page >= maxServerPages {
				return nil, errors.New("Plex pagination limit exceeded")
			}
			var raw struct {
				Container *struct {
					Size    *int         `json:"size"`
					Offset  *int         `json:"offset"`
					Total   *int         `json:"totalSize"`
					Records []plexRecord `json:"Metadata"`
				} `json:"MediaContainer"`
			}
			if err := serverGET(ctx, client, source, target, &offset, &raw); err != nil {
				return nil, err
			}
			c := raw.Container
			if c == nil || c.Size == nil || *c.Size != len(c.Records) || (c.Offset != nil && *c.Offset != offset) || len(result)+len(c.Records) > maxRecords {
				return nil, errors.New("invalid or oversized Plex inventory")
			}
			if c.Total != nil && (*c.Total < offset+len(c.Records) || *c.Total > maxRecords) {
				return nil, errors.New("invalid or oversized Plex inventory")
			}
			for _, r := range c.Records {
				if !plexKey.MatchString(r.Key) || r.Type != dir.Type || !validTitle(r.Title) || seen[r.Key] {
					return nil, errors.New("invalid or duplicate Plex record")
				}
				seen[r.Key] = true
				tmdb, tvdb := plexIDs(r)
				item := serverItem(source, r.Key, kind, r.Title, r.Year, tmdb, tvdb)
				if kind == "movie" {
					for _, m := range r.Media {
						for _, p := range m.Parts {
							item.SharedPaths = append(item.SharedPaths, p.File)
						}
					}
				} else {
					for _, loc := range r.Locations {
						item.SharedPaths = append(item.SharedPaths, loc.Path)
					}
				}
				if cut := medianame.EditionID(r.Edition); kind == "movie" && cut != "" {
					item.MovieEditions = []string{cut}
				}
				item.Recent = r.AddedAt
				item.Added = item.Recent
				for _, g := range r.Genres {
					item.Genres = append(item.Genres, g.Tag)
				}
				if kind == "series" && r.LeafCount != nil && *r.LeafCount >= 0 {
					item.FileCount = r.LeafCount
					if *r.LeafCount > 0 {
						item.FileState = "has_files"
					} else {
						item.FileState = "no_files"
					}
				}
				// Server inventory is evidence of presence; actual movie file
				// existence and playback have not been independently verified.
				result = append(result, item)
			}
			offset += len(c.Records)
			if c.Total != nil {
				if offset == *c.Total {
					break
				}
				if len(c.Records) == 0 {
					return nil, errors.New("incomplete Plex pagination")
				}
			} else if len(c.Records) < serverPageSize {
				break
			}
		}
	}
	return result, nil
}

type mediaBrowserRecord struct {
	MediaSources []struct {
		Name string `json:"Name"`
	} `json:"MediaSources"`
	Genres      []string          `json:"Genres"`
	Created     string            `json:"DateCreated"`
	ServerID    string            `json:"ServerId"`
	ID          string            `json:"Id"`
	Type        string            `json:"Type"`
	Name        string            `json:"Name"`
	Year        int               `json:"ProductionYear"`
	Location    string            `json:"LocationType"`
	Placeholder bool              `json:"IsPlaceHolder"`
	ProviderIDs map[string]string `json:"ProviderIds"`
}

func mediaBrowserInventory(ctx context.Context, client *http.Client, source SourceConfig) ([]contract.Item, error) {
	base, err := url.Parse(source.URL)
	if err != nil {
		return nil, errors.New("invalid configured endpoint")
	}
	result := []contract.Item{}
	seen := map[string]bool{}
	offset := 0
	for page := 0; page < maxServerPages; page++ {
		target := mediaBrowserBase(base, source.Kind).JoinPath("Items")
		q := target.Query()
		q.Set("Recursive", "true")
		q.Set("IncludeItemTypes", "Movie,Series")
		q.Set("Fields", "ProviderIds,Genres,DateCreated,MediaSources")
		q.Set("EnableTotalRecordCount", "true")
		q.Set("EnableImages", "false")
		q.Set("EnableUserData", "false")
		q.Set("IsMissing", "false")
		q.Set("IsPlaceHolder", "false")
		q.Set("StartIndex", strconv.Itoa(offset))
		q.Set("Limit", strconv.Itoa(serverPageSize))
		target.RawQuery = q.Encode()
		var raw struct {
			Items []mediaBrowserRecord `json:"Items"`
			Total *int                 `json:"TotalRecordCount"`
			Start *int                 `json:"StartIndex"`
		}
		if err := serverGET(ctx, client, source, target, nil, &raw); err != nil {
			return nil, err
		}
		if raw.Total == nil || raw.Items == nil || *raw.Total < offset+len(raw.Items) || *raw.Total > maxRecords || (raw.Start != nil && *raw.Start != offset) {
			return nil, errors.New("invalid or oversized media server inventory")
		}
		for _, r := range raw.Items {
			validID := jellyfinID.MatchString(r.ID)
			if source.Kind == "emby" {
				validID = plexKey.MatchString(r.ID) && r.ID != "0"
			}
			if !validID || !validTitle(r.Name) || (r.Type != "Movie" && r.Type != "Series") {
				return nil, errors.New("invalid media server record")
			}
			id := strings.ToLower(strings.ReplaceAll(r.ID, "-", ""))
			if seen[id] {
				return nil, errors.New("duplicate media server record")
			}
			seen[id] = true
			if strings.EqualFold(r.Location, "Virtual") || r.Placeholder {
				continue
			}
			kind := "movie"
			if r.Type == "Series" {
				kind = "series"
			}
			var tmdb, tvdb int
			for name, value := range r.ProviderIDs {
				switch strings.ToLower(name) {
				case "tmdb":
					tmdb = positiveID(value)
				case "tvdb":
					tvdb = positiveID(value)
				}
			}
			item := serverItem(source, id, kind, r.Name, r.Year, tmdb, tvdb)
			if kind == "movie" {
				titleCut := medianame.EditionID(r.Name)
				for _, version := range r.MediaSources {
					if cut := medianame.EditionID(version.Name); cut != "" && cut != titleCut && !slices.Contains(item.MovieEditions, cut) {
						item.MovieEditions = append(item.MovieEditions, cut)
					}
				}
				slices.Sort(item.MovieEditions)
			}
			item.Genres = r.Genres
			item.Recent = recentTime(r.Created)
			item.Added = item.Recent
			item.Players = player(source, r.ServerID, id)
			result = append(result, item)
		}
		offset += len(raw.Items)
		if offset == *raw.Total {
			return result, nil
		}
		if len(raw.Items) == 0 {
			return nil, errors.New("incomplete media server pagination")
		}
	}
	return nil, errors.New("media server pagination limit exceeded")
}
