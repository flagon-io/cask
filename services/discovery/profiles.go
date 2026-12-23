package discovery

import (
	"net/http"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validProfiles(p contract.QualityProfiles) bool {
	if p.Revision < 0 || len(p.Items) > 16 {
		return false
	}
	for i, v := range p.Items {
		if v.Name == "" || strings.TrimSpace(v.Name) != v.Name || !utf8.ValidString(v.Name) || utf8.RuneCountInString(v.Name) > 40 || strings.IndexFunc(v.Name, unicode.IsControl) >= 0 || !v.QualityLimits.Valid() {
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
	if p.Items == nil || !validProfiles(p) {
		return contract.QualityProfiles{}, failure(400, "Use up to 16 unique profile names, valid limits and distinct resolutions.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Profiles
	if current.Revision != p.Revision {
		return contract.QualityProfiles{}, failure(412, "Quality profiles changed. Reload before saving.")
	}
	if len(current.Items) == 0 && len(p.Items) == 0 || reflect.DeepEqual(current.Items, p.Items) {
		return p, nil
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
	register("GET /v1/quality-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.profiles(), nil) })
	register("PUT /v1/quality-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var p contract.QualityProfiles
		if err := decodeLimit(w, r, &p, 262144); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.saveProfiles(p)
		response(w, data, err)
	})
}
