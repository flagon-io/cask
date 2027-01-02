package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type managerQuality struct {
	Language              json.RawMessage
	FormatItems           []managerScore
	MinFormatScore        int
	MinUpgradeFormatScore int
	CutoffFormatScore     int
	Cutoff                int
	Name                  string
	Items                 []struct {
		ID      int
		Allowed bool
		Quality *struct {
			Name string
			ID   int
		}
		Items []struct{ Quality *struct{ Name string } }
	}
}

// The v3 managers store the least preferred tier first. Group membership
// inherits the parent's allowed flag, regardless of child allowed flags.
func (p managerQuality) order(source string) (contract.ManagerQualityOrder, bool) {
	out := contract.ManagerQualityOrder{SourceName: source, Name: strings.TrimSpace(p.Name), QualityTiers: []string{}, Resolutions: []string{}}
	if out.Name == "" || len(out.Name) > 128 || len(p.Items) == 0 || len(p.Items) > 128 {
		return out, false
	}
	// Profiles expose a preferred resolution and two fallbacks. Keep
	// later tiers of those resolutions, and report any others as omitted.
	included := map[string]bool{}
	for i := len(p.Items) - 1; i >= 0; i-- {
		item := p.Items[i]
		if !item.Allowed {
			continue
		}
		if len(item.Items) > 128 || (item.Quality != nil) == (len(item.Items) > 0) {
			return out, false
		}
		var group []string
		add := func(name string) {
			if key, res := medianame.QualityKey(name); key != "" && (included[res] || len(included) < 3) {
				included[res] = true
				group = append(group, key)
			} else {
				out.Unsupported++
			}
		}
		if item.Quality != nil {
			add(item.Quality.Name)
		}
		for _, child := range item.Items {
			if child.Quality == nil {
				return out, false
			}
			add(child.Quality.Name)
		}
		if len(group) > 0 {
			out.QualityTiers = append(out.QualityTiers, strings.Join(group, ","))
			id := item.ID
			if item.Quality != nil {
				id = item.Quality.ID
			}
			if p.Cutoff > 0 && id == p.Cutoff {
				if out.QualityCutoff != 0 {
					return out, false
				}
				out.QualityCutoff = len(out.QualityTiers)
			}
		}
	}
	if len(out.QualityTiers) == 0 {
		return out, true
	}
	order, ok := medianame.QualityOrder(out.QualityTiers)
	for _, res := range order {
		if res != "" {
			out.Resolutions = append(out.Resolutions, res)
		}
	}
	return out, ok
}

func (s *Service) managerOrders(ctx context.Context, src SourceConfig) []contract.ManagerQualityOrder {
	var profiles []managerQuality
	status, err := s.arrJSON(ctx, src, http.MethodGet, "qualityprofile", nil, nil, &profiles)
	if err != nil || status != http.StatusOK || profiles == nil || len(profiles) > 100 {
		return nil
	}
	formats := s.managerFormats(ctx, src, profiles)
	orders := make([]contract.ManagerQualityOrder, 0, len(profiles))
	for _, p := range profiles {
		order, ok := p.order(src.Name)
		if !ok {
			return nil
		}
		if src.Kind == "radarr" && len(p.Language) != 0 {
			order.ReleaseLanguage = radarrProfileLanguage(p.Language)
			order.LanguageUnsupported = order.ReleaseLanguage == ""
		}
		p.previewFormats(&order, formats, src.Kind, src.APIKey)
		orders = append(orders, order)
	}
	return orders
}

func (s *Service) serveManagerQuality(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "movie" && kind != "series" {
		w.WriteHeader(422)
		return
	}
	s.mu.Lock()
	generation := s.generation
	var sources []SourceConfig
	for _, src := range s.config.Sources {
		if mediaKind(src) == kind {
			sources = append(sources, src)
		}
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	results := make([][]contract.ManagerQualityOrder, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Go(func() { results[i] = s.managerOrders(ctx, src) })
	}
	wg.Wait()
	s.mu.Lock()
	changed := s.generation != generation
	s.mu.Unlock()
	if changed {
		w.WriteHeader(409)
		return
	}
	out := contract.ManagerQualityOrders{Items: []contract.ManagerQualityOrder{}}
	for _, orders := range results {
		if orders == nil {
			out.Unavailable++
			continue
		}
		out.Items = append(out.Items, orders...)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
