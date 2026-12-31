package discovery

import (
	"context"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// A title review is isolated from existing request and monitor choices.
// A client cannot turn an ordinary match into a new monitor by adding a title.
type delugeScope struct {
	automatic        bool
	watchSeasons     delugeSeasons
	watchLineups     map[int][]int
	namedEpisodes    map[[2]int]map[string]contract.Episode
	matchLooseTitles bool
	looseEpisodes    map[int]map[string]looseEpisode
	matchTitles      bool
	matchDates       bool
	state
	direct *contract.Media
	// One snapshot can cover many rows on the same Deluge connection.
	// Rebuild the list on confirmation, never across requests.
	byBinding map[string][]delugeCandidate
}

func (s *Service) delugeSnapshot() delugeScope {
	s.mu.Lock()
	defer s.mu.Unlock()
	return delugeScope{state: s.state, byBinding: make(map[string][]delugeCandidate)}
}

func (s *Service) delugeScope(ctx context.Context, title *contract.DelugeTitle) (delugeScope, error) {
	var direct *contract.Media
	if title != nil {
		if (title.Kind != "movie" && title.Kind != "series") || title.TMDBID < 1 || title.TMDBID > 2147483647 || !medianame.ValidEdition(title.Kind, title.MovieEdition) {
			return delugeScope{}, failure(400, "Select a movie or series and a valid edition.")
		}
		m, err := s.provider.detail(ctx, s.token(), title.Kind, title.TMDBID)
		if err != nil {
			return delugeScope{}, err
		}
		if m.Kind != title.Kind || m.TMDBID != title.TMDBID || !movieYear.MatchString(m.Year) || m.Title == "" {
			return delugeScope{}, failure(409, "Check the title and year before importing.")
		}
		m.Overview, m.Genres, m.BackdropURL, m.SeasonNumbers = "", nil, "", nil
		m.MovieEdition = title.MovieEdition
		direct = &m
	}
	scope := s.delugeSnapshot()
	scope.direct = direct
	if m := scope.direct; m != nil && (!scope.directTitleAvailable(*m) || m.Kind == "movie" && !scope.canAddDirectVideo(*m, time.Now().UTC())) {
		return scope, failure(409, "Check the release date, existing requests, Wanted monitors and manager settings before importing this title.")
	}
	return scope, nil
}

func (st state) directTitleAvailable(m contract.Media) bool {
	return !getRoute(st, m.Kind).Enabled && !st.blocks(m)
}

func (st state) canAddDirectVideo(m contract.Media, now time.Time) bool {
	if !st.directTitleAvailable(m) || !validMonitor(monitorRecord{Media: m}) || !released(m, now) {
		return false
	}
	if m.Kind == "movie" {
		return movieStatus(st, m) == "" && !monitorsTitle(st, m)
	}
	for _, r := range st.Requests {
		if sameTitle(r.Media, m) && (r.Status == "pending" || r.Status == "approved") && seasonRequested(r, m.SeasonNumber) {
			return false
		}
	}
	return st.freeDelugeEpisode(m)
}

type delugeCandidate struct {
	request contract.Request
	// A new job is needed for both an approved request and a one-time title.
	newJob bool
	title  string
}

func (scope delugeScope) candidates(binding string, now time.Time) []delugeCandidate {
	if m := scope.direct; m != nil {
		id := assignmentDigest("deluge-title", m.Kind, m.TMDBID, m.Title, m.Year, m.ReleaseDate, m.MovieEdition)[:32]
		return []delugeCandidate{{contract.Request{ID: id, Media: *m}, true, medianame.Words(m.Title) + " "}}
	}
	if cached, ok := scope.byBinding[binding]; ok {
		return cached
	}
	var out []delugeCandidate
	for _, mon := range scope.Monitors {
		r := contract.Request{ID: mon.ID, Media: mon.Media, Status: "approved"}
		if scope.acceptsDeluge(r, scope.Jobs[r.ID], binding, now) {
			out = append(out, delugeCandidate{r, false, medianame.Words(indexerTitle(r.Media)) + " "})
		}
	}
	for _, r := range scope.Requests {
		if scope.acceptsDelugeRequest(r, now) || scope.seriesApproval(r) {
			out = append(out, delugeCandidate{r, true, medianame.Words(r.Media.Title) + " "})
		}
	}
	if scope.byBinding != nil {
		scope.byBinding[binding] = out
	}
	return out
}
