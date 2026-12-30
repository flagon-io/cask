package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Verify against every connected library, even when the comparison displayed
// just one. Resolving a TVDB-only show can reveal a TMDB-only library match.
func sonarrCandidate(data snapshot, q contract.SonarrCheck) (contract.Item, bool) {
	var show contract.Item
	sources := map[string]contract.Source{}
	library := false
	for _, src := range data.sources {
		if !sourceRelevant("series", src) {
			continue
		}
		if src.Status != "connected" {
			return show, false
		}
		sources[src.ID] = src
		library = library || !manager(src)
	}
	p := q.Series
	if !library || p.Kind != "series" || p.TVDBID <= 0 || q.ResolvedTMDBID <= 0 || sources[p.SourceID].Kind != "sonarr" {
		return show, false
	}
	seen := map[string]bool{}
	for _, v := range data.items {
		if v.Kind != "series" || v.TVDBID != p.TVDBID && v.TMDBID != q.ResolvedTMDBID {
			continue
		}
		if seen[v.SourceID] || v.TVDBID != 0 && v.TVDBID != p.TVDBID || v.TMDBID != 0 && v.TMDBID != q.ResolvedTMDBID {
			return show, false
		}
		seen[v.SourceID] = true
		if v.SourceID == p.SourceID {
			if v.ID != p.ID || !v.Monitored || v.TVDBID != p.TVDBID || v.TMDBID != p.TMDBID {
				return show, false
			}
			show = v
			continue
		}
		if manager(sources[v.SourceID]) || v.IndexedEpisodes == nil || v.DuplicateEpisodes || v.AmbiguousEpisodes {
			return show, false
		}
		for _, ep := range q.Episodes {
			if v.IndexedEpisodes[[2]int{ep.SeasonNumber(q.Season), ep.Episode}] {
				return show, false
			}
		}
	}
	return show, show.ExternalID > 0
}

func selectedGaps(rows []contract.EpisodeObservation, q contract.SonarrSelection) bool {
	remaining := map[[2]int]contract.WantedEpisode{}
	ids := map[int]bool{}
	for _, ep := range q.Episodes {
		key := [2]int{ep.SeasonNumber(q.Season), ep.Episode}
		if ep.AirDateUTC == "" || ep.SonarrID <= 0 || ids[ep.SonarrID] || remaining[key].SonarrID != 0 {
			return false
		}
		ids[ep.SonarrID] = true
		remaining[key] = ep
	}
	for _, row := range rows {
		key := [2]int{row.Season, row.Episode}
		pick, ok := remaining[key]
		if ok && row.SonarrID == pick.SonarrID && row.AirDateUTC == pick.AirDateUTC && row.Monitored != nil && *row.Monitored && !row.SonarrFile {
			delete(remaining, key)
		}
	}
	return len(q.Episodes) > 0 && len(remaining) == 0
}

func (s *Service) verifySonarrEpisodes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var q contract.SonarrCheck
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q) != nil || q.ResolvedTMDBID < 1 || q.Series.TVDBID < 1 || len(q.Episodes) == 0 && q.Subscription == nil || len(q.Episodes) > 250 {
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	s.mu.Lock()
	cfg, generation, publications := s.config, s.generation, s.publications
	s.mu.Unlock()
	data := s.scan(ctx, cfg)
	s.probeSeriesEpisodes(ctx, cfg, data, map[int]bool{q.ResolvedTMDBID: true}, map[int]bool{q.Series.TVDBID: true})
	out := contract.SonarrVerified{EpisodeSeasonsChecked: true}
	if show, ok := sonarrCandidate(data, q); ok {
		for _, src := range cfg.Sources {
			if src.ID != show.SourceID || src.Kind != "sonarr" {
				continue
			}
			raw, detail, status := s.sonarrEpisodes(ctx, src, show)
			if status == 503 {
				w.WriteHeader(503)
				return
			}
			rows, valid := episodeRows(raw, show.ExternalID, nil)
			out.Verified = status == 200 && *detail.Monitored && valid && (len(q.Episodes) == 0 || selectedGaps(rows, q.SonarrSelection))
			if out.Verified && q.Subscription != nil {
				out.SubscriptionVerified = reflect.DeepEqual(detail.subscription(show, rows), q.Subscription)
				out.Verified = out.SubscriptionVerified
				if out.Verified {
					out.Known = map[int][]int{}
					for _, row := range rows {
						if _, ok := slices.BinarySearch(q.Subscription.Seasons, row.Season); ok {
							out.Known[row.Season] = append(out.Known[row.Season], row.Episode)
						}
					}
				}
			}
			break
		}
	}
	s.mu.Lock()
	changed := generation != s.generation || publications != s.publications
	s.mu.Unlock()
	if changed || ctx.Err() != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
