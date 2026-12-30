package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxComparedEpisodes = 10000

type sonarrEpisode struct {
	ID            int
	SeriesID      int
	SeasonNumber  *int
	EpisodeNumber *int
	HasFile       *bool
	Monitored     *bool
	AirDateUTC    string
}

// Resolve both records in the same inventory group. The caller never supplies
// a server address, upstream path or media server record ID.
func comparisonPair(data snapshot, id string, tvdb int, library string) (contract.Item, contract.Item, bool) {
	var show, other contract.Item
	for _, group := range data.comparison() {
		if group.status == "conflict" || group.status == "duplicate" || len(group.rows) > 12 {
			continue
		}
		for _, i := range group.rows {
			v := data.items[i]
			if v.ID != id || v.Kind != "series" || v.TVDBID != tvdb || v.ExternalID <= 0 {
				continue
			}
			show = v
			if library == "" {
				return show, other, true
			}
			for _, j := range group.rows {
				item := data.items[j]
				if item.SourceID == library && item.SourceID != show.SourceID && group.status == "shared" {
					return show, item, true
				}
			}
			return show, other, false
		}
	}
	return show, other, false
}

func episodeRows(raw []sonarrEpisode, series int, files map[[2]int]bool) ([]contract.EpisodeObservation, bool) {
	if raw == nil || len(raw) > maxComparedEpisodes || len(files) > maxComparedEpisodes {
		return nil, false
	}
	rows := make([]contract.EpisodeObservation, 0, len(raw))
	seen := map[[2]int]bool{}
	ids := map[int]bool{}
	for _, ep := range raw {
		if ep.ID < 1 || ids[ep.ID] || ep.SeriesID != series || ep.EpisodeNumber == nil || ep.SeasonNumber == nil || ep.HasFile == nil || ep.Monitored == nil {
			return nil, false
		}
		key := [2]int{*ep.SeasonNumber, *ep.EpisodeNumber}
		if key[0] < 0 || key[0] > 999 || key[1] < 1 || key[1] > 9999 || seen[key] {
			return nil, false
		}
		seen[key], ids[ep.ID] = true, true
		row := contract.EpisodeObservation{SonarrID: ep.ID, Season: key[0], Episode: key[1], SonarrFile: *ep.HasFile, Monitored: ep.Monitored}
		if ep.AirDateUTC != "" {
			at, err := time.Parse(time.RFC3339, ep.AirDateUTC)
			if err != nil {
				return nil, false
			}
			row.AirDateUTC = at.UTC().Format(time.RFC3339)
		}
		if files != nil {
			present := files[key]
			row.LibraryFile = &present
		}
		rows = append(rows, row)
	}
	for key, present := range files {
		if !present || seen[key] {
			continue
		}
		if len(rows) >= maxComparedEpisodes || key[0] < 0 || key[0] > 999 || key[1] < 1 || key[1] > 9999 {
			return nil, false
		}
		rows = append(rows, contract.EpisodeObservation{Season: key[0], Episode: key[1], LibraryFile: &present})
	}
	slices.SortFunc(rows, func(a, b contract.EpisodeObservation) int {
		if a.Season != b.Season {
			return a.Season - b.Season
		}
		return a.Episode - b.Episode
	})
	return rows, true
}

func (s *Service) serveEpisodeComparison(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	q := r.URL.Query()
	id, tvdb, library := q.Get("series_id"), positiveID(q.Get("tvdb_id")), q.Get("library")
	if id == "" || len(id) > 128 || tvdb == 0 || len(library) > 128 {
		w.WriteHeader(422)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	data, err := s.inventory(ctx)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	show, item, ok := comparisonPair(data, id, tvdb, library)
	if !ok {
		w.WriteHeader(409)
		return
	}
	s.mu.Lock()
	generation, publications := s.generation, s.publications
	var src, remote SourceConfig
	for _, source := range s.config.Sources {
		if source.ID == show.SourceID {
			src = source
		}
		if source.ID == library {
			remote = source
		}
	}
	current := data.at.Equal(s.cache.at)
	s.mu.Unlock()
	if !current {
		w.WriteHeader(409)
		return
	}
	if src.Kind != "sonarr" {
		w.WriteHeader(409)
		return
	}
	raw, detail, status := s.sonarrEpisodes(ctx, src, show)
	if status != 200 {
		w.WriteHeader(status)
		return
	}
	out := contract.EpisodeComparison{InventoryAt: data.at.UTC().Format(time.RFC3339), SeriesMonitored: *detail.Monitored, LibraryStatus: "unmatched"}
	var files map[[2]int]bool
	if library != "" {
		out.LibraryStatus = "unavailable"
		for _, source := range data.sources {
			if source.ID != library || source.Status != "connected" {
				continue
			}
			switch source.Kind {
			case "local":
				if item.AmbiguousEpisodes || item.DuplicateEpisodes {
					out.LibraryStatus = "ambiguous"
				} else {
					files = item.IndexedEpisodes
				}
			case "plex", "jellyfin", "emby":
				if remote.Kind == source.Kind {
					files = s.listEpisodes(ctx, remote, item.SourceRecordID, item.FileCount)
				}
			}
		}
		if files != nil {
			out.LibraryStatus = "verified"
		}
	}
	out.Episodes, ok = episodeRows(raw, show.ExternalID, files)
	if !ok {
		w.WriteHeader(503)
		return
	}
	out.Subscription = detail.subscription(show, out.Episodes)
	s.mu.Lock()
	changed := generation != s.generation || publications != s.publications
	s.mu.Unlock()
	if changed {
		w.WriteHeader(409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

type sonarrDetail struct {
	ID, TVDBID, TMDBID int
	Monitored          *bool
	Statistics         struct{ TotalEpisodeCount *int }
	MonitorNewItems    string
	Seasons            []sonarrSeason
}
type sonarrSeason struct {
	SeasonNumber *int
	Monitored    *bool
}

func (s *Service) sonarrEpisodes(ctx context.Context, src SourceConfig, show contract.Item) ([]sonarrEpisode, sonarrDetail, int) {
	key := strconv.Itoa(show.ExternalID)
	var detail sonarrDetail
	if status, err := s.arrJSON(ctx, src, http.MethodGet, "series/"+key, nil, nil, &detail); err != nil || status != http.StatusOK || detail.Monitored == nil {
		return nil, detail, 503
	}
	if detail.ID != show.ExternalID || detail.TVDBID != show.TVDBID || detail.TMDBID != show.TMDBID {
		return nil, detail, 409
	}
	var raw []sonarrEpisode
	if status, err := s.arrJSON(ctx, src, http.MethodGet, "episode", url.Values{"seriesId": {key}}, nil, &raw); err != nil || status != http.StatusOK || raw == nil || len(raw) > maxComparedEpisodes {
		return nil, detail, 503
	}
	if count := detail.Statistics.TotalEpisodeCount; count != nil && *count != len(raw) {
		return nil, detail, 409
	}
	return raw, detail, 200
}
