package discovery

import (
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

// Only summarize the approved scopes on this page. Episode monitors are
// independent of requests, so cancellation never stops an existing transfer.
func (st *state) episodeProgress(items []contract.Request) {
	type scope struct{ series, season int }
	progress := map[scope]*contract.EpisodeProgress{}
	for i := range items {
		r := &items[i]
		if r.Media.Kind != "series" || r.Status != "approved" || r.Fulfillment != nil {
			continue
		}
		key := scope{r.Media.TMDBID, -1}
		if r.Season != nil {
			key.season = *r.Season
		}
		r.EpisodeProgress = &contract.EpisodeProgress{}
		progress[key] = r.EpisodeProgress
	}
	if len(progress) == 0 {
		return
	}
	find := func(m contract.Media) *contract.EpisodeProgress {
		if m.Kind != "series" {
			return nil
		}
		if p := progress[scope{m.TMDBID, m.SeasonNumber}]; p != nil {
			return p
		}
		if m.SeasonNumber > 0 {
			return progress[scope{m.TMDBID, -1}]
		}
		return nil
	}
	for _, f := range st.Following {
		if f.Paused {
			continue
		}
		for key, p := range progress {
			if key.series == f.Series.TMDBID && (key.season < 0 && (f.All || f.Series.SeasonNumber > 0) || f.All && f.includesSeason(key.season) || !f.All && key.season == f.Series.SeasonNumber) {
				p.Following = true
			}
		}
	}
	now := time.Now().UTC()
	for _, m := range st.Monitors {
		p := find(m.Media)
		if p == nil {
			continue
		}
		n := 1 + max(0, m.Media.EpisodeEnd-m.Media.EpisodeNumber)
		p.Tracked += n
		switch st.Jobs[m.ID].monitorState(m.Media, now) {
		case "available":
			p.Available += n
		case "upcoming":
			p.Upcoming += n
		case "attention":
			p.Attention += n
		case "paused":
			p.Paused += n
		case "searching":
			p.Searching += n
		case "submitted":
			p.Submitted += n
		default:
			p.Active += n
		}
	}
	for i := range items {
		if p := items[i].EpisodeProgress; p != nil && !p.Following && p.Tracked == 0 {
			items[i].EpisodeProgress = nil
		}
	}
}
