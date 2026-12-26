package discovery

import (
	"net/http"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validSubtitleProfiles(p contract.SubtitleProfiles) bool {
	if p.Revision < 0 || len(p.Items) > 12 {
		return false
	}
	for i, item := range p.Items {
		if strings.TrimSpace(item.Name) != item.Name || item.Name == "" || !utf8.ValidString(item.Name) || utf8.RuneCountInString(item.Name) > 40 || strings.IndexFunc(item.Name, unicode.IsControl) >= 0 || len(item.Rules) < 1 || !validSubtitleRequirements(item.Rules) {
			return false
		}
		for _, prior := range p.Items[:i] {
			if strings.EqualFold(prior.Name, item.Name) {
				return false
			}
		}
	}
	return true
}

func validSubtitleRequirements(rules []contract.SubtitleRequirement) bool {
	if len(rules) > 5 {
		return false
	}
	seen := map[contract.SubtitleRequirement]bool{}
	for _, r := range rules {
		switch r.Language {
		case "en", "es", "fr", "de", "pt", "pt-br", "it", "nl", "sv", "da", "no", "fi", "pl", "uk", "ru", "tr", "ar", "he", "hi", "ja", "ko", "zh", "zh-hans", "zh-hant":
		default:
			return false
		}
		if seen[r] || (r.Kind != "full" && r.Kind != "accessible" && r.Kind != "forced") {
			return false
		}
		seen[r] = true
	}
	return true
}
func (s *Service) subtitleProfiles() contract.SubtitleProfiles {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.state.SubtitleProfiles
	if p.Items == nil {
		p.Items = []contract.SubtitleProfile{}
	}
	return p
}
func (s *Service) saveSubtitleProfiles(p contract.SubtitleProfiles) (contract.SubtitleProfiles, error) {
	if p.Items == nil || !validSubtitleProfiles(p) {
		return contract.SubtitleProfiles{}, failure(400, "Use unique names and one to five distinct subtitle requirements.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.SubtitleProfiles
	if current.Revision != p.Revision {
		return contract.SubtitleProfiles{}, failure(412, "Shared subtitle profiles changed. Reload before saving.")
	}
	if len(current.Items) == 0 && len(p.Items) == 0 || reflect.DeepEqual(current.Items, p.Items) {
		return p, nil
	}
	next := s.state
	p.Revision++
	next.SubtitleProfiles = p
	if err := s.commit(next); err != nil {
		return contract.SubtitleProfiles{}, err
	}
	return p, nil
}
func (s *Service) registerSubtitleProfiles(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("GET /v1/subtitle-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.subtitleProfiles(), nil) })
	register("PUT /v1/subtitle-profiles", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var p contract.SubtitleProfiles
		if err := decodeLimit(w, r, &p, 32768); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.saveSubtitleProfiles(p)
		response(w, data, err)
	})
}
