package discovery

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validProfile(v contract.ReleaseProfile) bool {
	return v.Name != "" && strings.TrimSpace(v.Name) == v.Name && utf8.ValidString(v.Name) && utf8.RuneCountInString(v.Name) <= 40 && strings.IndexFunc(v.Name, unicode.IsControl) < 0 && v.QualityLimits.Valid()
}

func profileByName(items []contract.ReleaseProfile, name string) (contract.ReleaseProfile, bool) {
	for _, p := range items {
		if p.Name == name {
			return p, true
		}
	}
	return contract.ReleaseProfile{}, false
}

func validProfiles(p contract.QualityProfiles) bool {
	if !validOverrides(p) || p.Revision < 0 || len(p.Items) > 16 || len(p.History) > 20 {
		return false
	}
	if p.TagRoutes != nil {
		if len(*p.TagRoutes) > 128 {
			return false
		}
		seen := map[string]bool{}
		for _, route := range *p.TagRoutes {
			if _, ok := profileByName(p.Items, route.Profile); !ok || !tagName.MatchString(route.Tag) || seen[route.Tag] {
				return false
			}
			seen[route.Tag] = true
		}
	}
	for _, version := range p.History {
		if _, err := time.Parse(time.RFC3339, version.ArchivedAt); err != nil || version.Revision < 1 || version.Revision >= p.Revision || !validProfile(version.Profile) {
			return false
		}
	}
	for i, v := range p.Items {
		if !validProfile(v) {
			return false
		}
		for _, other := range p.Items[:i] {
			if strings.EqualFold(other.Name, v.Name) {
				return false
			}
		}
	}
	return true
}

func (s *Service) profiles() contract.QualityProfiles {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.state.Profiles
	if p.Items == nil {
		p.Items = []contract.ReleaseProfile{}
	}
	return p
}

func (s *Service) saveProfiles(p contract.QualityProfiles) (contract.QualityProfiles, error) {
	p.Overrides = nil
	return s.storeProfiles(p, nil)
}

func (s *Service) storeProfiles(p contract.QualityProfiles, overrides map[string][]string) (contract.QualityProfiles, error) {
	p.History = nil // Only the service can archive a version.
	if p.Items == nil || !validProfiles(p) {
		return contract.QualityProfiles{}, failure(400, "Use valid quality profiles and map each Wanted tag to one existing profile.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Profiles
	if current.Revision != p.Revision {
		return contract.QualityProfiles{}, failure(412, "Quality profiles changed. Reload before saving.")
	}
	p.Overrides = mergeOverrides(current.Overrides, p.Items, overrides)
	if !validOverrides(p) {
		return contract.QualityProfiles{}, failure(400, "Invalid preset overrides.")
	}
	// Older clients update only profile definitions. Keep local routes unless
	// their destination was deleted. Explicit empty lists remove all routes.
	if p.TagRoutes == nil && current.TagRoutes != nil {
		routes := slices.DeleteFunc(slices.Clone(*current.TagRoutes), func(r contract.TagRoute) bool {
			_, ok := profileByName(p.Items, r.Profile)
			return !ok
		})
		p.TagRoutes = &routes
	}
	if p.TagRoutes != nil && len(*p.TagRoutes) == 0 {
		p.TagRoutes = nil
	}
	if (len(current.Items) == 0 && len(p.Items) == 0 || reflect.DeepEqual(current.Items, p.Items)) && reflect.DeepEqual(current.TagRoutes, p.TagRoutes) && reflect.DeepEqual(current.Overrides, p.Overrides) {
		p.History = current.History
		return p, nil
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	for _, old := range current.Items {
		index := slices.IndexFunc(p.Items, func(v contract.ReleaseProfile) bool { return strings.EqualFold(old.Name, v.Name) })
		if index >= 0 && reflect.DeepEqual(old, p.Items[index]) {
			continue
		}
		p.History = append(p.History, contract.ProfileVersion{Revision: current.Revision, ArchivedAt: stamp, Deleted: index < 0, Profile: old})
	}
	p.History = append(p.History, current.History...)
	if len(p.History) > 20 {
		p.History = p.History[:20]
	}
	next := s.state
	p.Revision++
	next.Profiles = p
	if err := s.commit(next); err != nil {
		return contract.QualityProfiles{}, err
	}
	return p, nil
}

func (s *Service) registerProfiles(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("GET /v1/quality-profiles/presets", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		out, err := s.reviewPresets()
		response(w, out, err)
	})
	register("PUT /v1/quality-profiles/presets", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.PresetUpdate
		if err := decodeLimit(w, r, &in, 262144); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.syncPresets(in)
		response(w, out, err)
	})
	register("POST /v1/quality-profiles/review", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var pack contract.ProfilePack
		if err := decodeLimit(w, r, &pack, contract.MaxProfileBytes); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.reviewProfiles(pack)
		response(w, out, err)
	})
	register("GET /v1/quality-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.profiles(), nil) })
	register("PUT /v1/quality-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var p contract.QualityProfiles
		if err := decodeLimit(w, r, &p, contract.MaxProfileBytes); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.saveProfiles(p)
		response(w, data, err)
	})
}

func (s *Service) reviewProfiles(pack contract.ProfilePack) (contract.ProfileReview, error) {
	var out contract.ProfileReview
	if pack.Format != "cask.quality.v1" || len(pack.Items) == 0 || !validProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: pack.Items}}) {
		return out, failure(400, "Use a Cask quality file with 1 to 16 unique profiles, valid limits and valid format patterns.")
	}
	saved := s.profiles()
	out.Revision = saved.Revision
	for _, p := range pack.Items {
		item := contract.ReviewedProfile{Profile: p}
		for _, local := range saved.Items {
			if strings.EqualFold(local.Name, p.Name) {
				item.Existing = local.Name
				break
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
