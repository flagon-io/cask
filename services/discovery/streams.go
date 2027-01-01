package discovery

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (st state) streamSetting(subject string) string {
	for _, grant := range st.Policy.Grants {
		if grant.Subject == subject && grant.StreamPolicy != "" {
			return grant.StreamPolicy
		}
	}
	return st.Policy.StreamPolicy
}
func (st state) streamPolicy(subject string) string {
	if v := st.streamSetting(subject); v != "" {
		return v
	}
	return requestsDisabled
}

func watchDetails(out *contract.MovieWatch, j fulfillmentJob, m contract.Media, now time.Time) {
	out.Searches = j.Searches
	if j.Rule != nil {
		out.Sources = 1 + len(j.Rule.AdditionalSources)
	}
	switch {
	case j.SpaceHold:
		out.Hold = "storage"
	case j.Display.ReleaseHold || m.Kind == "series" && !released(m, now):
		out.Hold = "release"
	case j.SearchFailures > 0:
		out.Hold = "backoff"
	case j.Display.Status == "monitoring" && j.NextAttempt.After(now):
		out.Hold = "scheduled"
	}
	if j.NextAttempt.After(now) {
		out.NextCheck = j.NextAttempt.UTC().Format(time.RFC3339)
	}
}
func liveTicket(t contract.StreamTicket) bool {
	at, err := time.Parse(time.RFC3339, t.Expires)
	return err == nil && at.After(time.Now()) && (t.State == "pending" || t.State == "approved")
}

func (s *Service) streamTickets(a actor) contract.StreamTickets {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := contract.StreamTickets{Items: []contract.StreamTicket{}}
	for _, t := range s.state.Streams {
		if liveTicket(t) && (t.Viewer == a.subject || a.admin && t.State == "pending") {
			list.Items = append(list.Items, t)
		}
	}
	return list
}

func (s *Service) streamMedia(ctx context.Context, in contract.StreamTitle) (contract.Media, []contract.Episode, error) {
	var empty contract.Media
	if in.TMDB < 1 || in.TMDB > 2147483647 || in.Season < 0 || in.Season > 999 || in.Episode < 0 || in.Episode > 9999 ||
		!(in.Kind == "movie" && in.Episode == 0 && in.Season == 0 || in.Kind == "series" && in.Episode > 0) {
		return empty, nil, failure(400, "Select a movie or one episode")
	}
	s.mu.Lock()
	window := s.state.Automation.MovieWindow
	s.mu.Unlock()
	if in.Kind == "series" {
		window = nil
	}
	m, err := s.provider.monitorDetail(ctx, s.token(), in.Kind, in.TMDB, window)
	if err != nil {
		return empty, nil, err
	}
	var episodes []contract.Episode
	if in.Kind == "series" {
		season, err := s.season(ctx, in.TMDB, in.Season)
		if err != nil {
			return empty, nil, err
		}
		episodes = season.Episodes
		idx := slices.IndexFunc(episodes, func(e contract.Episode) bool { return e.Number == in.Episode })
		if idx < 0 {
			return empty, nil, failure(404, "Episode unavailable")
		}
		m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate = in.Season, in.Episode, episodes[idx].AirDate
	}
	if m.ReleaseDate == "" || m.ReleaseDate > time.Now().UTC().Format(time.DateOnly) {
		return empty, nil, failure(409, "Waiting for a confirmed release date")
	}
	return m, episodes, nil
}

func (s *Service) openStream(ctx context.Context, a actor, in contract.StreamTitle) (contract.StreamTicket, error) {
	var empty contract.StreamTicket
	s.mu.Lock()
	mode := s.state.streamPolicy(a.subject)
	s.mu.Unlock()
	if mode == requestsDisabled {
		return empty, failure(403, "Streaming disabled")
	}
	m, _, err := s.streamMedia(ctx, in)
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createTicketLocked(a, in, m)
}
func (s *Service) createTicketLocked(a actor, in contract.StreamTitle, m contract.Media) (contract.StreamTicket, error) {
	var empty contract.StreamTicket
	mode := s.state.streamPolicy(a.subject)
	if mode == requestsDisabled || s.state.blocks(m) {
		return empty, failure(403, "Streaming disabled for this title or viewer")
	}
	if in.Kind == "movie" && s.state.Automation.Rule == nil || in.Kind == "series" && (!s.state.SeriesAutomation.Enabled || s.state.SeriesAutomation.Rule == nil) {
		return empty, failure(409, "Set up a source and Cask Torrent in the matching automation rule first")
	}
	next := s.state
	next.Streams = nil
	count := 0
	for _, t := range s.state.Streams {
		if !liveTicket(t) {
			continue
		}
		if t.Viewer == a.subject {
			if t.StreamTitle == in {
				if !t.Automatic && t.State == "approved" || t.State == "pending" && mode == approvalRequired || t.Automatic && mode == autoApprove {
					return t, nil
				}
				continue
			}
			count++
		}
		next.Streams = append(next.Streams, t)
	}
	if count >= 40 || len(next.Streams) >= 500 {
		return empty, failure(409, "Too many open streams. Close an earlier stream in Requests.")
	}
	id, err := ident.NewV7()
	if err != nil {
		return empty, err
	}
	t := contract.StreamTicket{ID: id, StreamTitle: in, Title: shorten(m.Title, 180), Viewer: a.subject, Expires: time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339), State: "pending"}
	if mode == autoApprove {
		t.State = "approved"
		t.Automatic = true
	}
	next.Streams = append(next.Streams, t)
	return t, s.commit(next)
}
func (s *Service) decideStream(a actor, id, status string) (contract.StreamTicket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, t := range s.state.Streams {
		if t.ID != id || !a.admin && t.Viewer != a.subject {
			continue
		}
		if status != "cancelled" && (!a.admin || status != "approved" && status != "declined") {
			return contract.StreamTicket{}, failure(403, "Administrator review required")
		}
		if t.State == status {
			return t, nil
		}
		if !liveTicket(t) || status != "cancelled" && t.State != "pending" {
			return contract.StreamTicket{}, failure(409, "Stream request changed")
		}
		t.State = status
		next := s.state
		next.Streams = slices.Clone(next.Streams)
		next.Streams[i] = t
		return t, s.commit(next)
	}
	return contract.StreamTicket{}, failure(404, "Stream request unavailable")
}

func (st state) approvedStream(a actor, id string) (contract.StreamTicket, *acquisition.MovieRule) {
	mode := st.streamPolicy(a.subject)
	for _, t := range st.Streams {
		if t.ID != id || t.Viewer != a.subject || t.State != "approved" || !liveTicket(t) || mode == requestsDisabled || t.Automatic && mode != autoApprove {
			continue
		}
		if t.Kind == "movie" {
			return t, st.Automation.Rule
		}
		if st.SeriesAutomation.Enabled {
			return t, st.SeriesAutomation.Rule
		}
	}
	return contract.StreamTicket{}, nil
}

func (s *Service) startStream(ctx context.Context, a actor, id string) (contract.MovieWatch, error) {
	var out contract.MovieWatch
	s.mu.Lock()
	t, rule := s.state.approvedStream(a, id)
	if rule != nil && !s.state.blocks(contract.Media{Kind: t.Kind, TMDBID: t.TMDB}) {
		if transfer := s.state.retainedTransfer(a, t.StreamTitle); transfer != "" {
			defer s.mu.Unlock()
			return s.bindStreamLocked(id, transfer, true)
		}
	}
	s.mu.Unlock()
	if rule == nil {
		return out, failure(403, "Stream permission unavailable")
	}
	m, episodes, err := s.streamMedia(ctx, t.StreamTitle)
	if err != nil {
		return out, err
	}
	current := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, latest := s.state.approvedStream(a, id)
		return latest == rule && !s.state.blocks(m) && (m.Kind != "movie" || (m.MovieWindow == nil && s.state.Automation.MovieWindow == nil || m.MovieWindow != nil && s.state.Automation.MovieWindow != nil && *m.MovieWindow == *s.state.Automation.MovieWindow))
	}
	if !current() {
		return out, failure(409, "Title or policy changed")
	}
	r := contract.Request{ID: t.ID, Media: m, RequestedBy: a.subject}
	q := searchWithRule(r, rule.Quality, rule)
	q.StreamOnly = true
	preview, selection, err := s.matchSearch(ctx, r, q, episodes)
	if err != nil {
		return out, failure(503, "Could not search the configured sources. Check source access and query limits.")
	}
	if preview.Best == nil || preview.Best.Protocol != "torrent" {
		return out, failure(409, "No playable torrent matched the configured sources and quality rules.")
	}
	q.Quality = selection.Quality
	s.applySkips(&q, m)
	if err := s.attachOriginalLanguage(ctx, &q, m); err != nil {
		return out, err
	}
	s.attachRuntime(ctx, &q, m, episodes)
	if !current() {
		return out, failure(409, "Title or policy changed")
	}
	// A library import may have completed during approval or search.
	check, cancel := context.WithTimeout(ctx, 3*time.Second)
	availability := s.monitorAvailability(check, m, fulfillmentJob{})
	cancel()
	if availability == "on_server" {
		return out, failure(409, "Already available. Open this title in Library to choose a player.")
	}
	if !current() {
		return out, failure(409, "Title or policy changed")
	}
	var result acquisition.MovieResult
	err = s.catalog.callAs(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("stream"), "POST", acquisition.MovieDispatch{Search: q, Selection: selection}, &result, a.subject)
	if err != nil || result.Status != "submitted" || !validBinding.MatchString(result.PreviewID) {
		return out, failure(409, "Cannot start this release. Check Cask Torrent, source settings and the temporary cache limit.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, latest := s.state.approvedStream(a, id); latest != rule || s.state.blocks(m) {
		return out, failure(403, "Stream permission changed")
	}
	return s.bindStreamLocked(id, result.PreviewID, false)
}

func (s *Service) bindStreamLocked(id, transfer string, retained bool) (contract.MovieWatch, error) {
	var out contract.MovieWatch
	for i, t := range s.state.Streams {
		if t.ID == id && t.Transfer != transfer {
			next := s.state
			next.Streams = slices.Clone(next.Streams)
			next.Streams[i].Transfer = transfer
			if err := s.commit(next); err != nil {
				return out, err
			}
			break
		}
	}
	out.State = "submitted"
	out.Transfer = transfer
	out.Retained = retained
	return out, nil
}

// Every torrent range, converted segment and progress operation is gated
// independently of the download decision. Older installs keep their previous
// access to confirmed downloads until a stream policy is selected.
func (st state) mayPlayTransfer(a actor, id string) bool {
	if !validBinding.MatchString(id) {
		return false
	}
	mode := st.streamPolicy(a.subject)
	if mode == autoApprove {
		return true
	}
	if mode == requestsDisabled {
		return st.streamSetting(a.subject) == ""
	}
	for _, t := range st.Streams {
		if t.Viewer == a.subject && t.Transfer == id && t.State == "approved" && !t.Automatic && liveTicket(t) {
			return true
		}
	}
	return false
}

func (s *Service) registerStreams(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	guard := func(fn func(http.ResponseWriter, *http.Request, actor)) func(http.ResponseWriter, *http.Request, actor) {
		return func(w http.ResponseWriter, r *http.Request, a actor) {
			if !canViewCatalog(r.Context()) {
				w.WriteHeader(403)
				return
			}
			fn(w, r, a)
		}
	}
	register("GET /v1/streams/authorize/{id}", false, guard(func(w http.ResponseWriter, r *http.Request, a actor) {
		s.mu.Lock()
		ok := s.state.mayPlayTransfer(a, r.PathValue("id"))
		s.mu.Unlock()
		if !ok {
			response(w, nil, failure(403, "Stream approval required. Open this title in Discover."))
			return
		}
		response(w, true, nil)
	}))
	register("GET /v1/streams", false, guard(func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.streamTickets(a), nil) }))
	register("POST /v1/streams", false, guard(func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.StreamTitle
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		t, err := s.openStream(r.Context(), a, in)
		response(w, t, err)
	}))
	register("PUT /v1/streams/{id}", false, guard(func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.Decision
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		t, err := s.decideStream(a, r.PathValue("id"), in.Status)
		response(w, t, err)
	}))
	register("POST /v1/streams/{id}/start", false, guard(func(w http.ResponseWriter, r *http.Request, a actor) {
		result, err := s.startStream(r.Context(), a, r.PathValue("id"))
		response(w, result, err)
	}))
}
