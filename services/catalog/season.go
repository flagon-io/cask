package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) seasonView(ctx context.Context, in contract.SeasonLookup) (contract.AvailabilityResult, error) {
	var empty contract.AvailabilityResult
	var q contract.AvailabilityQuery
	for _, ep := range in.Episodes {
		q.Items = append(q.Items, contract.MediaIdentity{Kind: "series", TMDBID: in.TMDBID, TVDBID: in.TVDBID, Season: in.Season, Episode: ep})
	}
	s.mu.Lock()
	cfg, generation := s.config, s.generation
	s.mu.Unlock()
	data, err := s.inventory(ctx)
	if err != nil {
		return empty, err
	}
	// Only probe this series, once per matching server record. Never mutate the shared inventory.
	var rows []contract.Item
	for _, item := range data.items {
		if item.Kind == "series" && (item.TMDBID == in.TMDBID || in.TVDBID > 0 && item.TVDBID == in.TVDBID) {
			rows = append(rows, item)
		}
	}
	data.items = rows
	if !s.sameSeasonGeneration(generation) {
		return empty, errors.New("inventory changed")
	}
	s.probeEpisodes(ctx, cfg, data, q)
	// A successful scan of an empty local library leaves it out of the
	// visible sources. Keep that evidence distinct from an unconfigured catalog.
	result := matchAvailability(data, q, data.files != nil)
	if ctx.Err() != nil || !s.sameSeasonGeneration(generation) {
		return empty, errors.New("inventory changed or timed out")
	}
	return result, nil
}

func (s *Service) sameSeasonGeneration(generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation == generation
}

func (s *Service) serveSeason(w http.ResponseWriter, r *http.Request) {
	var in contract.SeasonLookup
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || len(in.Episodes) < 1 || len(in.Episodes) > 2000 || in.TMDBID < 1 || in.TMDBID > 2147483647 || in.TVDBID < 0 || in.TVDBID > 2147483647 || in.Season < 0 || in.Season > 999 {
		http.Error(w, "invalid season", 400)
		return
	}
	seen := map[int]bool{}
	for _, ep := range in.Episodes {
		if ep < 1 || ep > 9999 || seen[ep] {
			http.Error(w, "invalid episode", 400)
			return
		}
		seen[ep] = true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	out, err := s.seasonView(ctx, in)
	if err != nil {
		http.Error(w, "inventory unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}
