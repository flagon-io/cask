package discovery

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func keyOf(m contract.Media) contract.WatchlistKey {
	return contract.WatchlistKey{Kind: m.Kind, TMDBID: m.TMDBID}
}

// Public sources can fill the same number of slots as an empty Wanted queue.
// Private account watchlists use a separate per-kind provider limit.
const maxListSize = maxRequests
const maxSourcePages = 250
const maxAccountListSize = 1000

type publicListPage struct {
	ID    json.Number
	Name  string
	Count *int `json:"item_count"`
	Page  int
	Items []tmdbMedia
}

func (s *Service) publicList(ctx context.Context, id int) (contract.ListPreview, error) {
	var none contract.ListPreview
	if id < 1 || id > 2147483647 {
		return none, failure(400, "Enter a valid TMDB list ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 38*time.Second)
	defer cancel()
	token := s.token()
	number := strconv.Itoa(id)
	fetch := func(page int, data *publicListPage) error {
		target := s.provider.base.JoinPath("list", number)
		target.RawQuery = "page=" + strconv.Itoa(page)
		if err := s.provider.get(ctx, token, target, data); err != nil {
			if problem, ok := err.(serviceError); ok && problem.status == 404 {
				return failure(404, "TMDB list not found. Check the ID and list visibility.")
			}
			return err
		}
		if data.ID.String() != number || data.Items == nil || data.Count == nil || *data.Count < 0 || data.Page != 0 && data.Page != page {
			return failure(503, "Invalid TMDB list response")
		}
		return nil
	}
	var first publicListPage
	if err := fetch(1, &first); err != nil {
		return none, err
	}
	total, size := *first.Count, len(first.Items)
	if total > maxListSize {
		return none, failure(400, "Choose a TMDB list with up to 5,000 entries")
	}
	incomplete := failure(503, "Incomplete or changing TMDB list. Preview again.")
	out := contract.ListPreview{ListID: id, Name: shorten(strings.TrimSpace(first.Name), 150), Items: []contract.Media{}}
	if total == 0 && size == 0 {
		return out, nil
	}
	if size == 0 || size > total {
		return none, incomplete
	}
	pages := (total + size - 1) / size
	if pages > maxSourcePages {
		return none, failure(400, "Choose a TMDB list with up to 250 pages")
	}

	// Count provider rows before filtering. A repeated boundary can indicate
	// an insertion during pagination. Never save a partial subscription baseline.
	seen := map[contract.WatchlistKey]int{}
	appendPage := func(page int, data publicListPage) error {
		if *data.Count != total || len(data.Items) != min(size, total-(page-1)*size) {
			return incomplete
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
			if !ok || m.TMDBID > 2147483647 {
				continue
			}
			k := keyOf(m)
			if prior := seen[k]; prior != 0 {
				if prior != page {
					return incomplete
				}
				continue
			}
			seen[k] = page
			out.Items = append(out.Items, bookmark(m))
		}
		return nil
	}
	if err := appendPage(1, first); err != nil {
		return none, err
	}
	// Bound concurrency and buffered provider responses while retaining list order.
	for start := 2; start <= pages; start += 3 {
		var batch [3]publicListPage
		var errs [3]error
		var wg sync.WaitGroup
		n := min(3, pages-start+1)
		for i := range n {
			wg.Go(func() { errs[i] = fetch(start+i, &batch[i]) })
		}
		wg.Wait()
		for i := range n {
			if errs[i] != nil {
				return none, errs[i]
			}
			if err := appendPage(start+i, batch[i]); err != nil {
				return none, err
			}
		}
	}
	return out, nil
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
