package discovery

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validWatchlists(lists map[string]contract.Watchlist) bool {
	for owner, list := range lists {
		if !validFollow(list.Following) || owner == "" || len(owner) > 256 || list.Revision < 0 || list.Items == nil || len(list.Items) > 100 {
			return false
		}
		seen := map[string]bool{}
		for _, m := range list.Items {
			key := m.Kind + strconv.Itoa(m.TMDBID)
			if !validKind(m.Kind) || m.TMDBID < 1 || m.TMDBID > 2147483647 || m.Title == "" || seen[key] {
				return false
			}
			seen[key] = true
		}
	}
	return true
}

func (s *Service) watchlist(ctx context.Context, a actor, change *contract.WatchlistChange) (contract.Watchlist, error) {
	list, err := s.watchlistSnapshot(ctx, a, change)
	if err != nil {
		return contract.Watchlist{}, err
	}
	return s.presentWatchlist(ctx, list), nil
}

func (s *Service) presentWatchlist(ctx context.Context, list contract.Watchlist) contract.Watchlist {
	// Personal bookmarks never store current library access or request status.
	list.Items = slices.Clone(list.Items)
	s.markRequests("all", list.Items)
	if canViewCatalog(ctx) {
		s.enrich(ctx, list.Items)
	}
	return list
}

func (s *Service) watchlistSnapshot(ctx context.Context, a actor, in *contract.WatchlistChange) (contract.Watchlist, error) {
	var none contract.Watchlist
	if in != nil && (!validKind(in.Kind) || in.TMDBID < 1 || in.TMDBID > 2147483647 || in.Revision < 0 || in.Action != "save" && in.Action != "remove") {
		return none, failure(400, "Invalid watchlist change")
	}
	var title contract.Media
	for {
		s.mu.Lock()
		current, ok := s.state.Watchlists[a.subject]
		if !ok {
			current.Items = []contract.Media{}
		}
		if in == nil {
			s.mu.Unlock()
			return current, nil
		}
		i := slices.IndexFunc(current.Items, func(m contract.Media) bool { return m.Kind == in.Kind && m.TMDBID == in.TMDBID })
		if (i >= 0) == (in.Action == "save") {
			s.mu.Unlock()
			return current, nil
		}
		if current.Revision != in.Revision {
			s.mu.Unlock()
			return none, failure(409, "Your watchlist changed. Refresh and try again.")
		}
		if in.Action == "save" && len(current.Items) >= 100 {
			s.mu.Unlock()
			return none, failure(409, "Your watchlist holds 100 titles. Remove one to save another.")
		}
		if in.Action == "save" && title.TMDBID == 0 {
			// Resolve canonical metadata outside the lock and recheck the revision.
			s.mu.Unlock()
			m, err := s.provider.detail(ctx, s.token(), in.Kind, in.TMDBID)
			if err != nil {
				return none, err
			}
			title = bookmark(m)
			continue
		}
		defer s.mu.Unlock()
		if i >= 0 {
			current.Items = slices.Delete(slices.Clone(current.Items), i, i+1)
		} else {
			current.Items = append([]contract.Media{title}, current.Items...)
		}
		return s.saveWatchlistLocked(a.subject, current, in.Action == "save")
	}
}

func bookmark(m contract.Media) contract.Media {
	return contract.Media{Kind: m.Kind, TMDBID: m.TMDBID, TVDBID: m.TVDBID, Title: m.Title, Year: m.Year, ReleaseDate: m.ReleaseDate, Rating: m.Rating, PosterURL: m.PosterURL}
}

// Caller holds s.mu and owns any changed slices.
func (s *Service) saveWatchlistLocked(owner string, current contract.Watchlist, checkSize bool) (contract.Watchlist, error) {
	var none contract.Watchlist
	next := s.state
	next.Watchlists = maps.Clone(next.Watchlists)
	if next.Watchlists == nil {
		next.Watchlists = map[string]contract.Watchlist{}
	}
	current.Revision++
	next.Watchlists[owner] = current
	if checkSize {
		if data, err := json.Marshal(next.Watchlists); err != nil || len(data) > 8<<20 {
			return none, failure(409, "Watchlist storage is full")
		}
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return current, nil
}

func (s *Service) registerHome(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("POST /v1/watchlist/preview", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ListSource
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.publicList(r.Context(), in.ListID)
		response(w, out, err)
	})
	register("PUT /v1/watchlist/follow", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.WatchlistFollow
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.followList(r.Context(), a, in, time.Now().UTC())
		if err == nil {
			out = s.presentWatchlist(r.Context(), out)
		}
		response(w, out, err)
	})
	register("PUT /v1/watchlist/import", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.WatchlistImport
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.importList(r.Context(), a, in)
		if err == nil {
			out = s.presentWatchlist(r.Context(), out)
		}
		response(w, out, err)
	})
	for _, method := range []string{"GET", "PUT"} {
		register(method+" /v1/watchlist", false, func(w http.ResponseWriter, r *http.Request, a actor) {
			var change *contract.WatchlistChange
			if method == "PUT" {
				change = &contract.WatchlistChange{}
				if err := decode(w, r, change); err != nil {
					response(w, nil, err)
					return
				}
			}
			list, err := s.watchlist(r.Context(), a, change)
			response(w, list, err)
		})
	}
	register("GET /v1/trending", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		window := r.URL.Query().Get("window")
		if window != "day" && window != "week" {
			response(w, nil, failure(400, "Choose day or week"))
			return
		}
		target := s.provider.base.JoinPath("trending", "all", window)
		out, err := s.provider.titlePage(r.Context(), s.token(), target, "all", "", 1, filters{})
		if err == nil {
			s.markRequests("all", out.Items)
			if canViewCatalog(r.Context()) {
				s.enrich(r.Context(), out.Items)
			}
		}
		response(w, out, err)
	})
}
