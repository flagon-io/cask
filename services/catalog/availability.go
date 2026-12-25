package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxAvailabilityItems = 100

func validLookup(q contract.AvailabilityQuery) bool {
	if len(q.Items) == 0 || len(q.Items) > maxAvailabilityItems {
		return false
	}
	for _, item := range q.Items {
		if (item.Season != 0 || item.Episode != 0) && (item.Kind != "series" || item.Season < 0 || item.Season > 999 || item.Episode < 1 || item.Episode > 9999) {
			return false
		}
		if (item.Kind != "movie" && item.Kind != "series") || item.TMDBID < 1 || item.TMDBID > 2147483647 || item.TVDBID < 0 || item.TVDBID > 2147483647 {
			return false
		}
	}
	return true
}
func sourceRelevant(kind string, s contract.Source) bool {
	return s.Kind == "local" || s.Kind == "plex" || s.Kind == "jellyfin" || s.Kind == "emby" || (kind == "movie" && s.Kind == "radarr") || (kind == "series" && s.Kind == "sonarr")
}
func (s *Service) Availability(ctx context.Context, q contract.AvailabilityQuery) (contract.AvailabilityResult, error) {
	data, err := s.inventory(ctx)
	if err != nil {
		return contract.AvailabilityResult{}, err
	}
	return matchAvailability(data, q, false), nil
}
func matchAvailability(data snapshot, q contract.AvailabilityQuery, standalone bool) contract.AvailabilityResult {
	type key struct {
		kind string
		id   int
	}
	tmdb := map[key]string{}
	// TVDB fallback is accepted only when the upstream has no TMDB identity
	// or has the SAME TMDB identity. Conflicting IDs must never match.
	tvdb := map[key][]contract.Item{}
	sources := map[string]contract.Source{}
	complete := map[string]bool{}
	for _, kind := range []string{"movie", "series"} {
		relevant, healthy := 0, 0
		for _, src := range data.sources {
			sources[src.ID] = src
			if sourceRelevant(kind, src) {
				relevant++
				if src.Status == "connected" {
					healthy++
				}
			}
		}
		complete[kind] = (relevant > 0 || standalone) && relevant == healthy
	}
	rank := func(item contract.Item) string {
		src := sources[item.SourceID]
		if src.Kind == "local" || src.Kind == "plex" || src.Kind == "jellyfin" || src.Kind == "emby" {
			return "on_server"
		}
		return "managed"
	}
	merge := func(a, b string) string {
		if a == "on_server" || b == "on_server" {
			return "on_server"
		}
		if a == "managed" || b == "managed" {
			return "managed"
		}
		return ""
	}
	for _, item := range data.items {
		if item.TMDBID > 0 {
			k := key{item.Kind, item.TMDBID}
			tmdb[k] = merge(tmdb[k], rank(item))
		}
		if item.TVDBID > 0 && item.Kind == "series" {
			k := key{item.Kind, item.TVDBID}
			tvdb[k] = append(tvdb[k], item)
		}
	}
	out := contract.AvailabilityResult{Items: make([]contract.AvailabilityMatch, 0, len(q.Items))}
	for _, item := range q.Items {
		match := tmdb[key{item.Kind, item.TMDBID}]
		var players []contract.PlayerLink
		if len(q.Items) == 1 && item.Episode == 0 {
			for _, v := range data.items {
				if v.Kind == item.Kind && v.TMDBID == item.TMDBID && len(v.Players) > 0 && (item.TVDBID == 0 || v.TVDBID == 0 || v.TVDBID == item.TVDBID) {
					players = v.Players
					break
				}
			}
		}
		if item.Kind == "series" && item.TVDBID > 0 {
			for _, v := range tvdb[key{item.Kind, item.TVDBID}] {
				if v.TMDBID == 0 || v.TMDBID == item.TMDBID {
					match = merge(match, rank(v))
				}
			}
		}
		if item.Episode > 0 {
			match = episodeState(data, item, sources)
		}
		if match == "" {
			if complete[item.Kind] {
				match = "no_match"
			} else {
				match = "unknown"
			}
		}
		out.Items = append(out.Items, contract.AvailabilityMatch{MediaIdentity: item, State: match, Players: players})
	}
	return out
}
func (s *Service) registerAvailability(mux *http.ServeMux, token string) {
	mux.Handle("POST /v1/availability/season", auth.RequireService(token, http.HandlerFunc(s.serveSeason)))
	mux.Handle("POST /v1/availability", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q contract.AvailabilityQuery
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !validLookup(q) {
			http.Error(w, "invalid availability query", 400)
			return
		}
		var v contract.AvailabilityResult
		var err error
		if r.URL.Query().Get("fresh") == "true" {
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			s.mu.Lock()
			cfg, generation := s.config, s.generation
			s.mu.Unlock()
			data := s.scan(ctx, cfg)
			upgrade := r.URL.Query().Get("upgrade") == "true"
			// Upgrades use only manager identities and source health. Do not
			// fetch entire episode lists from every playback server per batch.
			if !upgrade {
				s.probeEpisodes(ctx, cfg, data, q)
			}
			s.mu.Lock()
			changed := generation != s.generation
			s.mu.Unlock()
			if changed || ctx.Err() != nil {
				http.Error(w, "inventory changed or timed out", 503)
				return
			}
			if upgrade {
				v = upgradeAvailability(data, q)
			} else {
				v = matchAvailability(data, q, true)
			}
		} else {
			v, err = s.Availability(r.Context(), q)
		}
		if err != nil {
			http.Error(w, "inventory unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(v)
	})))
}

// A series record alone never establishes that a particular episode exists.
// Unresolved server inventories and ambiguous compound files block a grab.
func episodeState(data snapshot, q contract.MediaIdentity, sources map[string]contract.Source) string {
	state := ""
	for _, record := range data.items {
		if record.Kind != "series" || !(record.TMDBID == q.TMDBID || q.TVDBID > 0 && record.TVDBID == q.TVDBID) {
			continue
		}
		switch sources[record.SourceID].Kind {
		case "local", "plex", "jellyfin", "emby":
			if record.IndexedEpisodes == nil || record.TMDBID != 0 && record.TMDBID != q.TMDBID || q.TVDBID != 0 && record.TVDBID != 0 && record.TVDBID != q.TVDBID {
				state = "unknown"
				continue
			}
			if record.IndexedEpisodes[[2]int{q.Season, q.Episode}] {
				return "on_server"
			}
			if record.AmbiguousEpisodes {
				state = "unknown"
			}
		case "sonarr":
			return "managed"
		default:
			state = "unknown"
		}
	}
	return state
}

// Upgrade searches expect the monitor's own file to be visible, which normally
// outranks a manager match. Check managers separately against the same scan.
func upgradeAvailability(data snapshot, q contract.AvailabilityQuery) contract.AvailabilityResult {
	managers := snapshot{sources: data.sources}
	managed := map[string]bool{}
	for _, src := range data.sources {
		managed[src.ID] = src.Kind == "radarr" || src.Kind == "sonarr"
	}
	for _, v := range data.items {
		if managed[v.SourceID] {
			managers.items = append(managers.items, v)
		}
	}
	out := matchAvailability(managers, q, true)
	for i, v := range out.Items {
		if v.State == "no_match" {
			out.Items[i].State = "upgrade_clear"
		}
	}
	return out
}
