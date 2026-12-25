package discovery

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func validSearches(list contract.SavedSearches) bool {
	if list.Revision < 0 || list.Items == nil || len(list.Items) > 20 {
		return false
	}
	pins := 0
	ids, names := map[string]bool{}, map[string]bool{}
	for _, v := range list.Items {
		name := strings.ToLower(strings.TrimSpace(v.Name))
		if !ident.ValidV7(v.ID) || ids[v.ID] || names[name] || name == "" || utf8.RuneCountInString(v.Name) > 64 {
			return false
		}
		ids[v.ID], names[name] = true, true
		if v.Pinned {
			pins++
		}
		f := filters{release: v.Release, sort: v.Sort, year: v.Year}
		if !f.valid() || v.Release == "" || v.Sort == "" || v.Year > 9999 || v.Rating < 0 || v.Rating > 10 || v.Genre < 0 || v.Genre > 2147483647 || !watchRegionPattern.MatchString(v.Region) {
			return false
		}
		if !validKind(v.Kind) && !(v.Kind == "all" && v.Query != "") {
			return false
		}
		if strings.TrimSpace(v.Query) != v.Query || utf8.RuneCountInString(v.Query) > 200 || v.Provider < 0 || v.Provider > 2147483647 || v.Query != "" && (v.Provider != 0 || v.Sort != "popular") {
			return false
		}
	}
	return pins <= 3
}

func validSavedState(saved map[string]contract.SavedSearches) bool {
	for owner, list := range saved {
		if owner == "" || len(owner) > 256 || !validSearches(list) {
			return false
		}
	}
	return true
}

func (s *Service) savedSearches(a actor, in *contract.SavedSearches) (contract.SavedSearches, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.state.Saved[a.subject]
	if !ok {
		current.Items = []contract.SavedSearch{}
	}
	if in == nil {
		return current, nil
	}
	if !validSearches(*in) {
		return contract.SavedSearches{}, failure(400, "Check your filters and use unique search names. Save up to 20 searches and pin up to three.")
	}
	if slices.Equal(current.Items, in.Items) {
		return current, nil
	}
	if in.Revision != current.Revision {
		return contract.SavedSearches{}, failure(409, "Your saved searches changed. Reload the list and try again.")
	}
	next := s.state
	next.Saved = maps.Clone(s.state.Saved)
	if next.Saved == nil {
		next.Saved = map[string]contract.SavedSearches{}
	}
	updated := contract.SavedSearches{Revision: current.Revision + 1, Items: slices.Clone(in.Items)}
	next.Saved[a.subject] = updated
	if err := s.commit(next); err != nil {
		return contract.SavedSearches{}, err
	}
	return updated, nil
}
