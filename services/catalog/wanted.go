package catalog

import (
	"encoding/json"
	"github.com/flagon-io/cask/services/catalog/contract"
	"net/http"
)

// Validate the entire selection against one catalog snapshot. This grants
// no ownership or permission to submit a download.
func wantedMatches(data snapshot, picks []contract.WantedIdentity) bool {
	if len(picks) < 1 || len(picks) > 20 {
		return false
	}
	left := make(map[contract.WantedIdentity]bool, len(picks))
	for _, pick := range picks {
		if pick.ID == "" || pick.SourceID == "" || left[pick] {
			return false
		}
		left[pick] = true
	}
	for _, group := range data.comparison() {
		if group.status != "manager_only" || len(group.rows) != 1 {
			continue
		}
		v := data.items[group.rows[0]]
		if !v.Monitored || v.FileCount == nil || *v.FileCount != 0 {
			continue
		}
		id := contract.WantedIdentity{ID: v.ID, SourceID: v.SourceID, Kind: v.Kind, TMDBID: v.TMDBID}
		if v.Kind == "series" {
			id.TVDBID = v.TVDBID
		}
		delete(left, id)
	}
	return len(left) == 0
}

func (s *Service) verifyWanted(w http.ResponseWriter, r *http.Request) {
	var q contract.WantedCheck
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&q) != nil || len(q.Items) < 1 || len(q.Items) > 20 {
		w.WriteHeader(400)
		return
	}
	data, err := s.inventory(r.Context())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(contract.WantedVerified{Verified: wantedMatches(data, q.Items)})
}
