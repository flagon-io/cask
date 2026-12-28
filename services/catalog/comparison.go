package catalog

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type comparisonSet struct {
	rows   []int
	status string
}

func manager(src contract.Source) bool { return src.Kind == "radarr" || src.Kind == "sonarr" }

// Link observations for review only. Never feed these groups into availability,
// player selection or delegation. A bridge between conflicting IDs is evidence
// of a conflict, not permission to treat the records as the same title.
func compareSources(data snapshot) []comparisonSet {
	type identity struct {
		namespace string
		id        int
	}
	first := make(map[identity]int)
	parents := make([]int, len(data.items))
	root := func(i int) int {
		for parents[i] != i {
			parents[i] = parents[parents[i]]
			i = parents[i]
		}
		return i
	}
	for i, v := range data.items {
		parents[i] = i
		link := func(key identity) {
			if key.id <= 0 {
				return
			}
			if j, ok := first[key]; ok {
				a, b := root(i), root(j)
				parents[max(a, b)] = min(a, b)
			} else {
				first[key] = i
			}
		}
		link(identity{v.Kind, v.TMDBID})
		if v.Kind == "series" {
			link(identity{"tvdb", v.TVDBID})
		}
	}
	// The snapshot is sorted by title and ID. Keep that order for keyset paging.
	var sets []comparisonSet
	positions := make(map[int]int)
	for i := range data.items {
		r := root(i)
		if i == r {
			positions[r] = len(sets)
			sets = append(sets, comparisonSet{})
		}
		g := &sets[positions[r]]
		g.rows = append(g.rows, i)
	}
	sources := map[string]contract.Source{}
	complete := map[string]bool{}
	for _, kind := range []string{"movie", "series"} {
		var managers, libraries int
		healthy := true
		for _, s := range data.sources {
			sources[s.ID] = s
			if !sourceRelevant(kind, s) {
				continue
			}
			if manager(s) {
				managers++
			} else {
				libraries++
			}
			healthy = healthy && s.Status == "connected"
		}
		complete[kind] = healthy && managers > 0 && libraries > 0
	}
	for i := range sets {
		g := &sets[i]
		kind := data.items[g.rows[0]].Kind
		tmdb, tvdb, managers := 0, 0, 0
		conflict, duplicate := false, false
		seen := map[string]bool{}
		for _, j := range g.rows {
			item := data.items[j]
			if item.TMDBID > 0 {
				conflict = conflict || tmdb > 0 && tmdb != item.TMDBID
				tmdb = item.TMDBID
			}
			if kind == "series" && item.TVDBID > 0 {
				conflict = conflict || tvdb > 0 && tvdb != item.TVDBID
				tvdb = item.TVDBID
			}
			if manager(sources[item.SourceID]) {
				managers++
			}
			duplicate = duplicate || seen[item.SourceID]
			seen[item.SourceID] = true
		}
		switch {
		case conflict:
			g.status = "conflict"
		case duplicate || managers > 1:
			g.status = "duplicate"
		case tmdb == 0 && tvdb == 0:
			g.status = "unidentified"
		case managers > 0 && managers < len(g.rows):
			g.status = "shared"
		case !complete[kind]:
			g.status = "incomplete"
		case managers > 0:
			g.status = "manager_only"
		default:
			g.status = "library_only"
		}
	}
	return sets
}

func (s *Service) serveComparison(w http.ResponseWriter, r *http.Request, token string) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	q := r.URL.Query()
	limit, err := strconv.Atoi(q.Get("limit"))
	kind, status := q.Get("kind"), q.Get("status")
	if err != nil || limit < 1 || limit > 100 || utf8.RuneCountInString(q.Get("query")) > 100 || (kind != "" && kind != "movie" && kind != "series") {
		w.WriteHeader(422)
		return
	}
	switch status {
	case "", "conflict", "duplicate", "unidentified", "incomplete", "manager_only", "library_only", "shared":
	default:
		w.WriteHeader(422)
		return
	}
	pager, err := paging.New(w, r, token, r.Header.Get("X-Cask-Viewer"))
	if err != nil {
		w.WriteHeader(422)
		return
	}
	data, err := s.inventory(r.Context())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	query := strings.ToLower(strings.TrimSpace(q.Get("query")))
	out := contract.Comparison{Sources: data.sources, ManagersReadOnly: s.managersReadOnly, RefreshedAt: data.at.Format(time.RFC3339), Counts: map[string]int{}, Groups: []contract.ComparisonGroup{}}
	sets := data.comparison()
	var hits []int
	for i, g := range sets {
		if kind != "" && data.items[g.rows[0]].Kind != kind {
			continue
		}
		if query != "" {
			found := false
			for _, j := range g.rows {
				v := data.items[j]
				if strings.Contains(strings.ToLower(v.Title), query) || v.TMDBID > 0 && strconv.Itoa(v.TMDBID) == query || v.Kind == "series" && v.TVDBID > 0 && strconv.Itoa(v.TVDBID) == query {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		out.Counts[g.status]++
		if status == "" || status == g.status {
			hits = append(hits, i)
		}
	}
	out.Total = len(hits)
	start, end := pager.Window(len(hits), 0, limit, false, func(i int) paging.Key {
		v := data.items[sets[hits[i]].rows[0]]
		return paging.Key{Name: strings.ToLower(v.Title), ID: v.ID}
	})
	sources := map[string]contract.Source{}
	for _, src := range data.sources {
		sources[src.ID] = src
	}
	for _, i := range hits[start:end] {
		g := sets[i]
		v := data.items[g.rows[0]]
		row := contract.ComparisonGroup{ID: v.ID, Kind: v.Kind, Status: g.status, RecordCount: len(g.rows)}
		for _, j := range g.rows[:min(12, len(g.rows))] {
			item := &data.items[j]
			record := contract.ComparisonRecord{SourceID: item.SourceID, Title: item.Title, Year: item.Year, TMDBID: item.TMDBID, FileCount: item.FileCount}
			if item.Kind == "series" {
				record.TVDBID = item.TVDBID
			}
			if manager(sources[item.SourceID]) {
				record.Monitored = &item.Monitored
				if item.Kind == "series" && item.TVDBID > 0 && item.ExternalID > 0 && sources[item.SourceID].Kind == "sonarr" && g.status != "conflict" && g.status != "duplicate" && len(g.rows) <= 12 {
					row.SonarrID = item.ID
				}
			}
			row.Records = append(row.Records, record)
		}
		out.Groups = append(out.Groups, row)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
