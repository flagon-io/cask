package discovery

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func keyOf(m contract.Media) contract.WatchlistKey {
	return contract.WatchlistKey{Kind: m.Kind, TMDBID: m.TMDBID}
}

func (s *Service) publicList(ctx context.Context, id int) (contract.ListPreview, error) {
	var none contract.ListPreview
	if id < 1 || id > 2147483647 {
		return none, failure(400, "Enter a valid TMDB list ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	token := s.token()
	number := strconv.Itoa(id)
	target := s.provider.base.JoinPath("list", number)
	out := contract.ListPreview{ListID: id, Items: []contract.Media{}}
	seen := map[contract.WatchlistKey]bool{}
	total, read := -1, 0
	for page := 1; page <= 5; page++ {
		target.RawQuery = "page=" + strconv.Itoa(page)
		var data struct {
			ID    json.Number
			Name  string
			Count *int `json:"item_count"`
			Page  int
			Items []tmdbMedia
		}
		if err := s.provider.get(ctx, token, target, &data); err != nil {
			if problem, ok := err.(serviceError); ok && problem.status == 404 {
				return none, failure(404, "TMDB list not found. Check the ID and list visibility.")
			}
			return none, err
		}
		if data.ID.String() != number || data.Items == nil || data.Count == nil || *data.Count < 0 || data.Page != 0 && data.Page != page {
			return none, failure(503, "Invalid TMDB list response")
		}
		if page == 1 {
			total = *data.Count
			if total > 100 {
				return none, failure(400, "Choose a TMDB list with up to 100 entries")
			}
			out.Name = shorten(strings.TrimSpace(data.Name), 150)
		}
		read += len(data.Items)
		if *data.Count != total || read > total || read < total && len(data.Items) == 0 {
			break
		}
		for _, raw := range data.Items {
			kind := "movie"
			switch raw.MediaType {
			case "tv":
				kind = "series"
			case "movie", "":
			default:
				continue
			}
			m, ok := raw.media(kind)
			if !ok || m.TMDBID > 2147483647 || seen[keyOf(m)] {
				continue
			}
			seen[keyOf(m)] = true
			out.Items = append(out.Items, bookmark(m))
		}
		if read == total {
			return out, nil
		}
	}
	return none, failure(503, "Incomplete TMDB list. Preview again.")
}

func (s *Service) importList(ctx context.Context, a actor, in contract.WatchlistImport) (contract.Watchlist, error) {
	var none contract.Watchlist
	if in.Revision < 0 || len(in.Titles) == 0 || len(in.Titles) > 100 {
		return none, failure(400, "Choose 1 to 100 titles")
	}
	wanted := map[contract.WatchlistKey]bool{}
	for _, key := range in.Titles {
		if !validKind(key.Kind) || key.TMDBID < 1 || key.TMDBID > 2147483647 || wanted[key] {
			return none, failure(400, "Invalid or repeated title")
		}
		wanted[key] = true
	}
	// Re-read the source. A client supplies only identities, never saved metadata.
	source, err := s.publicList(ctx, in.ListID)
	if err != nil {
		return none, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Watchlists[a.subject]
	saved := map[contract.WatchlistKey]bool{}
	for _, m := range current.Items {
		saved[keyOf(m)] = true
	}
	var add []contract.Media
	for _, m := range source.Items {
		k := keyOf(m)
		if wanted[k] {
			delete(wanted, k)
			if !saved[k] {
				add = append(add, m)
			}
		}
	}
	if len(wanted) > 0 {
		return none, failure(409, "The source list changed. Preview again.")
	}
	if len(add) == 0 {
		return current, nil
	}
	if current.Revision != in.Revision {
		return none, failure(409, "Your watchlist changed. Preview again.")
	}
	if len(add)+len(current.Items) > 100 {
		return none, failure(409, "Your watchlist holds 100 titles. Select fewer titles.")
	}
	current.Items = append(add, current.Items...)
	return s.saveWatchlistLocked(a.subject, current, true)
}
