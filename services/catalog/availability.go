package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxAvailabilityItems = 500

func validLookup(q contract.AvailabilityQuery) bool {
	if len(q.Items) == 0 || len(q.Items) > maxAvailabilityItems {
		return false
	}
	if keys := q.RecoverParts; keys != nil {
		if q.RecoverSeries != nil || len(keys) < 1 || len(keys) > 11 || len(q.Items) != 1 || q.Items[0].Kind != "movie" || q.Items[0].MovieEdition != "" {
			return false
		}
		for i, key := range keys {
			if !digest.MatchString(key) || i > 0 && key <= keys[i-1] {
				return false
			}
		}
	}
	if r := q.RecoverSeries; r != nil {
		if !matchKey.MatchString(r.ItemID) || r.Inode == 0 || len(q.Items) > 8 {
			return false
		}
		for _, item := range q.Items {
			if item.Kind != "series" || item.Episode == 0 || item.TMDBID != q.Items[0].TMDBID || item.TVDBID != q.Items[0].TVDBID || item.Season != q.Items[0].Season {
				return false
			}
		}
	}
	for _, item := range q.Items {
		if !medianame.ValidEdition(item.Kind, item.MovieEdition) {
			return false
		}
		// Large movie selections use a single inventory snapshot. Keep
		// episode scans and mixed queries at their existing bound.
		if len(q.Items) > 100 && item.Kind != "movie" {
			return false
		}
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
	tvdb := map[int]string{}
	// Keep both directions so a matching source cannot hide a conflicting
	// one. Zero means absent and -1 means multiple observed counterparts.
	seriesTVDB, seriesTMDB := map[int]int{}, map[int]int{}
	link := func(index map[int]int, id, other int) {
		if prior := index[id]; prior != 0 && prior != other {
			index[id] = -1
		} else {
			index[id] = other
		}
	}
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
	// A different cut is safe to add only when every matching file is
	// accounted for locally and no other source claims this title.
	movieFiles := map[int][]*contract.Item{}
	partIssues := map[int]bool{}
	for _, id := range q.Items {
		if id.Kind == "movie" && (len(q.Items) == 1 || id.MovieEdition != "") {
			movieFiles[id.TMDBID] = nil
		}
	}
	for i, item := range data.items {
		if item.Kind == "movie" && item.MoviePartIssue && item.TMDBID > 0 {
			partIssues[item.TMDBID] = true
		}
		if _, wanted := movieFiles[item.TMDBID]; wanted && item.Kind == "movie" {
			movieFiles[item.TMDBID] = append(movieFiles[item.TMDBID], &data.items[i])
		}
		if item.TMDBID > 0 {
			k := key{item.Kind, item.TMDBID}
			tmdb[k] = merge(tmdb[k], rank(item))
		}
		if item.TVDBID > 0 && item.Kind == "series" {
			tvdb[item.TVDBID] = merge(tvdb[item.TVDBID], rank(item))
			if item.TMDBID != 0 {
				link(seriesTVDB, item.TMDBID, item.TVDBID)
				link(seriesTMDB, item.TVDBID, item.TMDBID)
			}
		}
	}
	out := contract.AvailabilityResult{Items: make([]contract.AvailabilityMatch, 0, len(q.Items))}
	for _, item := range q.Items {
		match := tmdb[key{item.Kind, item.TMDBID}]
		if item.Kind == "series" {
			knownTMDB, knownTVDB := seriesTMDB[item.TVDBID], seriesTVDB[item.TMDBID]
			if knownTVDB == -1 || (knownTMDB != 0 && knownTMDB != item.TMDBID) ||
				(item.TVDBID > 0 && knownTVDB != 0 && knownTVDB != item.TVDBID) {
				out.Items = append(out.Items, contract.AvailabilityMatch{MediaIdentity: item, State: "unknown"})
				continue
			}
			match = merge(match, tvdb[item.TVDBID])
		}
		var editions []string
		if item.Kind == "movie" && match == "on_server" && (len(q.Items) == 1 || item.MovieEdition != "") {
			known := complete["movie"]
			for _, v := range movieFiles[item.TMDBID] {
				switch sources[v.SourceID].Kind {
				case "local":
					if v.FileCount == nil || *v.FileCount == 0 || *v.FileCount != len(v.MovieEditions) {
						known = false
					}
				case "plex", "jellyfin", "emby":
					// Remote metadata can confirm presence, never absence.
					known = false
				default:
					known = false
					continue
				}
				for _, id := range v.MovieEditions {
					if slices.Contains(editions, id) {
						known = false
					} else {
						editions = append(editions, id)
					}
				}
			}
			slices.Sort(editions)
			if known && item.MovieEdition != "" && !slices.Contains(editions, item.MovieEdition) {
				match = ""
			}
		}
		var players []contract.PlayerLink
		if len(q.Items) == 1 && item.Episode == 0 {
			for _, v := range data.items {
				if v.Kind == item.Kind && v.TMDBID == item.TMDBID && len(v.Players) > 0 && (item.TVDBID == 0 || v.TVDBID == 0 || v.TVDBID == item.TVDBID) {
					players = v.Players
					break
				}
			}
		}
		if item.Kind == "movie" && partIssues[item.TMDBID] {
			match = "unknown"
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
		out.Items = append(out.Items, contract.AvailabilityMatch{MediaIdentity: item, State: match, Players: players, MovieEditions: editions})
	}
	return out
}

// Exclude only the exact surviving discs from this fresh scan. Other
// copies, management claims and unhealthy sources still block restoration.
func excludeMovieParts(data *snapshot, id int, keys []string) bool {
	for i, item := range data.items {
		if item.SourceID == localID && item.Kind == "movie" && item.TMDBID == id && item.MoviePartIssue &&
			item.FileCount != nil && *item.FileCount == len(keys) && slices.Equal(item.MoviePartKeys, keys) {
			data.items = slices.Delete(slices.Clone(data.items), i, i+1)
			return true
		}
	}
	return false
}

func (s *Service) invalidateInventory() {
	// Discard scans started before publication without signalling a
	// manager configuration change to unrelated in-flight checks.
	s.mu.Lock()
	s.publications++
	s.cache = snapshot{}
	s.mu.Unlock()
}

func (s *Service) registerAvailability(mux *http.ServeMux, token string) {
	mux.Handle("POST /v1/availability/invalidate", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.invalidateInventory()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{}")
	})))
	mux.Handle("POST /v1/availability/season", auth.RequireService(token, http.HandlerFunc(s.serveSeason)))
	mux.Handle("POST /v1/availability", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q contract.AvailabilityQuery
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || d.Decode(new(any)) != io.EOF || !validLookup(q) ||
			(q.RecoverSeries != nil || q.RecoverParts != nil) && (s.library == "" || r.URL.Query().Get("fresh") != "true" || r.URL.Query().Get("upgrade") == "true") {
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
			saved := s.matches
			changed := generation != s.generation
			s.mu.Unlock()
			if changed || ctx.Err() != nil {
				http.Error(w, "inventory changed or timed out", 503)
				return
			}
			if upgrade {
				v = upgradeAvailability(data, q)
			} else {
				if q.RecoverParts != nil && !excludeMovieParts(&data, q.Items[0].TMDBID, q.RecoverParts) {
					http.Error(w, "movie parts changed", http.StatusConflict)
					return
				}
				v = matchAvailability(data, q, true)
				attachSeriesLinks(data, v, false)
				if q.RecoverSeries != nil {
					verifySeriesRecovery(data, v, *q.RecoverSeries, saved[q.RecoverSeries.ItemID])
				}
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
	managed := false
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
			// A manager can sort before a verified local or Plex episode.
			managed = true
		default:
			state = "unknown"
		}
	}
	if managed {
		return "managed"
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
	attachSeriesLinks(data, out, true)
	for i, v := range out.Items {
		if v.Kind == "movie" {
			if item := uniqueLocalMovie(data, v.TMDBID); item != nil {
				out.Items[i].LocalMovieID = item.ID
				out.Items[i].LocalMovieKey = linkedMovieKey(item, v.MovieEdition)
				if item.MatchToken != "" && item.LocalTitle != "" {
					out.Items[i].LinkedMovieKey = out.Items[i].LocalMovieKey
					if key := out.Items[i].LinkedMovieKey; key != "" {
						out.Items[i].MovieRecoveryProof = matchDigest(item.ID, item.MatchAnchor, key)
					}
				}
			}
		}
		if v.State == "no_match" {
			out.Items[i].State = "upgrade_clear"
		}
	}
	return out
}

func seriesDirectoryAnchor(id string, inode uint64) string {
	return matchDigest(id, fmt.Sprint(inode))
}

// Never infer permission from an empty inventory. Verify the pinned folder
// against the saved match, then keep all normal conflict and source checks.
func verifySeriesRecovery(data snapshot, out contract.AvailabilityResult, r contract.SeriesRecovery, prior savedMatch) {
	anchor := seriesDirectoryAnchor(r.ItemID, r.Inode)
	identity := out.Items[0].MediaIdentity
	if prior.Kind != "series" || prior.TMDBID != identity.TMDBID || prior.Anchor != anchor ||
		identity.TVDBID > 0 && prior.TVDBID > 0 && prior.TVDBID != identity.TVDBID {
		for i := range out.Items {
			out.Items[i].LinkedSeriesID = ""
		}
		return
	}
	for _, item := range data.items {
		if item.SourceID == localID && item.Kind == "series" && (item.ID == r.ItemID || item.TMDBID == identity.TMDBID || identity.TVDBID > 0 && item.TVDBID == identity.TVDBID) {
			// A visible show still needs the ordinary unique, unambiguous link.
			return
		}
	}
	for i := range out.Items {
		if out.Items[i].State == "no_match" {
			out.Items[i].LinkedSeriesID = r.ItemID
		}
	}
}

// Only fresh authenticated lookups can prove a manually linked series.
// A duplicate local identity or ambiguous inventory invalidates that proof.
// Restoring a missing episode still requires its surviving series directory.
func attachSeriesLinks(data snapshot, out contract.AvailabilityResult, upgrade bool) {
	series := map[int]*contract.Item{}
	for i := range data.items {
		v := &data.items[i]
		if v.Kind != "series" || v.SourceID != localID || v.TMDBID <= 0 {
			continue
		}
		if _, exists := series[v.TMDBID]; exists {
			series[v.TMDBID] = nil
		} else {
			series[v.TMDBID] = v
		}
	}
	for i, q := range out.Items {
		v := series[q.TMDBID]
		if q.Kind != "series" || v == nil || v.LooseSeries || v.AmbiguousEpisodes || v.DuplicateEpisodes ||
			q.TVDBID > 0 && v.TVDBID > 0 && q.TVDBID != v.TVDBID || upgrade && !v.IndexedEpisodes[[2]int{q.Season, q.Episode}] {
			continue
		}
		if upgrade {
			out.Items[i].LocalSeriesID = v.ID
		}
		if v.MatchToken != "" && v.LocalTitle != "" {
			out.Items[i].LinkedSeriesID = v.ID
		}
	}
}
