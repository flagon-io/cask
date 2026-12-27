package discovery

import (
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Monitor IDs change when tracking is removed and recreated. Group by
// canonical episode number within the authorized title, never by release.
func requestNumbers(r contract.Request, m contract.Media, add func(episodeNumber)) {
	if m.Kind != "series" || m.TMDBID != r.Media.TMDBID || m.SeasonNumber < 0 || m.SeasonNumber > 999 ||
		r.Season == nil && m.SeasonNumber == 0 || r.Season != nil && *r.Season != m.SeasonNumber {
		return
	}
	last := max(m.EpisodeNumber, m.EpisodeEnd)
	if m.EpisodeNumber < 1 || last > 9999 || last-m.EpisodeNumber >= 8 {
		return
	}
	for n := m.EpisodeNumber; n <= last; n++ {
		add(episodeNumber{m.SeasonNumber, n})
	}
}

func (s *Service) requestEpisodes(a actor, id, query string, limit int, pager *paging.Pager) (contract.RequestEpisodePage, error) {
	s.mu.Lock()
	st := s.state
	s.mu.Unlock()
	var none contract.RequestEpisodePage
	i := slices.IndexFunc(st.Requests, func(r contract.Request) bool {
		return r.ID == id && (a.admin || r.RequestedBy == a.subject)
	})
	if a.subject == "" || i < 0 {
		return none, failure(404, "Request not found")
	}
	r := st.Requests[i]
	if r.Status != "approved" || r.Media.Kind != "series" || st.Jobs[id].Display.ID != "" {
		return none, failure(409, "Choose an approved series request with independent episode tracking")
	}
	approved, err := time.Parse(time.RFC3339Nano, r.UpdatedAt)
	if err != nil {
		return none, failure(409, "Could not verify request approval time")
	}
	now := time.Now().UTC()
	rows := map[episodeNumber]*contract.RequestEpisode{}
	for i := range st.Monitors {
		m := &st.Monitors[i]
		requestNumbers(r, m.Media, func(k episodeNumber) {
			row := &contract.RequestEpisode{Season: k.season, Episode: k.episode, Status: st.Jobs[m.ID].monitorState(m.Media, now), History: []contract.FulfillmentMilestone{}}
			if m.Media.EpisodeEnd == 0 {
				row.Name = shorten(m.EpisodeName, 180)
			}
			rows[k] = row
		})
	}
	for i := len(st.History) - 1; i >= 0; i-- {
		e := &st.History[i].Event
		if e.Request {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, e.At)
		if err != nil || at.Before(approved) {
			continue
		}
		requestNumbers(r, e.Media, func(k episodeNumber) {
			row := rows[k]
			if row == nil {
				row = &contract.RequestEpisode{Season: k.season, Episode: k.episode, Status: "removed"}
				rows[k] = row
			}
			if len(row.History) < 50 {
				row.History = append(row.History, e.FulfillmentMilestone)
			}
		})
	}
	search := parseMonitorSearch(query)
	var keys []episodeNumber
	for k, row := range rows {
		m := monitorRecord{Media: contract.Media{Kind: "series", SeasonNumber: k.season, EpisodeNumber: k.episode}, EpisodeName: row.Name}
		label := row.Status
		switch row.Status {
		case "active":
			label += " in progress"
		case "attention":
			label += " needs"
		case "removed":
			label += " tracking"
		}
		if query != "" && !search.matches(m, label) {
			continue
		}
		keys = append(keys, k)
	}
	rank := func(k episodeNumber) int { return k.season*10000 + k.episode }
	slices.SortFunc(keys, func(a, b episodeNumber) int { return rank(a) - rank(b) })
	start, end := pager.Window(len(keys), 0, limit, false, func(i int) paging.Key {
		return paging.Key{Rank: int64(rank(keys[i])), ID: strconv.Itoa(rank(keys[i]))}
	})
	out := contract.RequestEpisodePage{Total: len(keys), Items: []contract.RequestEpisode{}}
	for _, key := range keys[start:end] {
		row := rows[key]
		slices.Reverse(row.History)
		out.Items = append(out.Items, *row)
	}
	return out, nil
}
