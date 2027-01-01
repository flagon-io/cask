package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/pkg/vpnroute"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const DefaultTMDBURL = "https://api.themoviedb.org/3"

var posterPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|png|webp)$`)

type tmdb struct {
	base   *url.URL
	client *http.Client
}

type tmdbMedia struct {
	OriginalLanguage string        `json:"original_language"`
	Regional         regionalDates `json:"release_dates"`
	Seasons          []struct {
		Number *int `json:"season_number"`
	} `json:"seasons"`
	Collection *struct {
		ID   int
		Name string
	} `json:"belongs_to_collection"`
	MediaType       string  `json:"media_type"`
	GenreIDs        []int   `json:"genre_ids"`
	ID              int     `json:"id"`
	Title           string  `json:"title"`
	Name            string  `json:"name"`
	ReleaseDate     string  `json:"release_date"`
	FirstAirDate    string  `json:"first_air_date"`
	Overview        string  `json:"overview"`
	Poster          string  `json:"poster_path"`
	Backdrop        string  `json:"backdrop_path"`
	Adult           bool    `json:"adult"`
	VoteAverage     float64 `json:"vote_average"`
	Runtime         int     `json:"runtime"`
	NumberOfSeasons int     `json:"number_of_seasons"`
	Genres          []struct {
		Name string `json:"name"`
	} `json:"genres"`

	ExternalIDs *struct {
		TVDBID int `json:"tvdb_id"`
	} `json:"external_ids"`
}

func newTMDB(raw string) (tmdb, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return tmdb{}, errors.New("invalid TMDB base URL")
	}
	return tmdb{u, &http.Client{
		Transport:     vpnroute.Transport("metadata", nil),
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (t tmdb) get(ctx context.Context, token string, target *url.URL, out any) error {
	return t.getLimited(ctx, token, target, out, 2<<20)
}

func (t tmdb) getLimited(ctx context.Context, token string, target *url.URL, out any, max int) error {
	if token == "" {
		return failure(503, "TMDB is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return failure(503, "Metadata provider unavailable")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := t.client.Do(req)
	if err != nil {
		return failure(503, "Metadata provider unavailable")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 404:
		return failure(404, "Title not found")
	case 401, 403:
		return failure(503, "TMDB rejected its configured token")
	case 429:
		return failure(503, "TMDB rate limit reached; try again later")
	default:
		return failure(503, "Metadata provider unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(max)+1))
	if err != nil || len(b) > max || json.Unmarshal(b, out) != nil {
		return failure(503, "Invalid metadata provider response")
	}
	return nil
}
func validKind(kind string) bool { return kind == "movie" || kind == "series" }
func providerKind(kind string) string {
	if kind == "series" {
		return "tv"
	}
	return "movie"
}
func shorten(v string, max int) string {
	r := []rune(v)
	if len(r) > max {
		return string(r[:max])
	}
	return v
}
func (m tmdbMedia) media(kind string) (contract.Media, bool) {
	title, date := m.Title, m.ReleaseDate
	if kind == "series" {
		title, date = m.Name, m.FirstAirDate
	}
	title = strings.TrimSpace(title)
	if m.ID <= 0 || m.Adult || title == "" {
		return contract.Media{}, false
	}
	v := contract.Media{Kind: kind, TMDBID: m.ID, Title: shorten(title, 250), Overview: shorten(m.Overview, 1600)}
	if code := medianame.TrackLanguage(m.OriginalLanguage); medianame.ValidReleaseLanguage(code) {
		v.OriginalLanguage = code
	}
	if _, err := time.Parse(time.DateOnly, date); err == nil {
		v.ReleaseDate = date
	}
	if len(date) >= 4 {
		if year, e := strconv.Atoi(date[:4]); e == nil && year >= 1000 && year <= 9999 {
			v.Year = date[:4]
		}
	}
	if m.VoteAverage > 0 && m.VoteAverage <= 10 {
		v.Rating = m.VoteAverage
	}
	if kind == "movie" && m.Runtime > 0 && m.Runtime < 10000 {
		v.RuntimeMinutes = m.Runtime
	}
	if kind == "series" && m.NumberOfSeasons > 0 && m.NumberOfSeasons < 1000 {
		v.SeasonCount = m.NumberOfSeasons
	}
	for _, genre := range m.Genres {
		if len(v.Genres) >= 20 {
			break
		}
		if genre.Name != "" {
			v.Genres = append(v.Genres, shorten(genre.Name, 60))
		}
	}
	if kind == "series" && m.ExternalIDs != nil && m.ExternalIDs.TVDBID > 0 && m.ExternalIDs.TVDBID <= 2147483647 {
		v.TVDBID = m.ExternalIDs.TVDBID
	}
	if posterPath.MatchString(m.Poster) {
		v.PosterURL = "https://image.tmdb.org/t/p/w342" + m.Poster
	}
	if posterPath.MatchString(m.Backdrop) {
		v.BackdropURL = "https://image.tmdb.org/t/p/w1280" + m.Backdrop
	}
	return v, true
}
func (t tmdb) search(ctx context.Context, token, kind, query string, page int) (contract.SearchResult, error) {
	return t.browse(ctx, token, kind, query, page, "", 0, filters{})
}

var watchRegionPattern = regexp.MustCompile(`^[A-Z]{2}$`)

func (t tmdb) watchProviders(ctx context.Context, token, kind, region string) (contract.WatchProviders, error) {
	if !validKind(kind) || !watchRegionPattern.MatchString(region) {
		return contract.WatchProviders{}, failure(400, "Invalid media type or region")
	}
	target := t.base.JoinPath("watch", "providers", providerKind(kind))
	target.RawQuery = url.Values{"watch_region": {region}}.Encode()
	var raw struct {
		Results []struct {
			ID   int    `json:"provider_id"`
			Name string `json:"provider_name"`
			Logo string `json:"logo_path"`
		} `json:"results"`
	}
	if err := t.get(ctx, token, target, &raw); err != nil {
		return contract.WatchProviders{}, err
	}
	if raw.Results == nil || len(raw.Results) > 2000 {
		return contract.WatchProviders{}, failure(503, "Invalid streaming provider response")
	}
	out := contract.WatchProviders{Region: region, Items: []contract.WatchProvider{}}
	seen := map[int]bool{}
	for _, p := range raw.Results {
		if p.ID <= 0 || p.ID > 2147483647 || strings.TrimSpace(p.Name) == "" || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		v := contract.WatchProvider{ID: p.ID, Name: shorten(p.Name, 100)}
		if posterPath.MatchString(p.Logo) {
			v.LogoURL = "https://image.tmdb.org/t/p/w92" + p.Logo
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}
func (t tmdb) browse(ctx context.Context, token, kind, query string, page int, region string, provider int, f filters) (contract.SearchResult, error) {
	query = strings.TrimSpace(query)
	if (!validKind(kind) && !(kind == "all" && query != "")) || !f.valid() || utf8.RuneCountInString(query) > 200 || page < 1 || page > 500 {
		return contract.SearchResult{}, failure(400, "Invalid search")
	}
	if provider < 0 || provider > 2147483647 || (provider > 0 && (!watchRegionPattern.MatchString(region) || strings.TrimSpace(query) != "")) {
		return contract.SearchResult{}, failure(400, "Choose a streaming region and provider, or search by title")
	}
	path := []string{"search", providerKind(kind)}
	if strings.TrimSpace(query) == "" {
		path = []string{providerKind(kind), "popular"}
	}
	if kind == "all" {
		path = []string{"search", "multi"}
	}
	if query == "" && (provider > 0 || f.filtered()) {
		path = []string{"discover", providerKind(kind)}
	}
	target := t.base.JoinPath(path...)
	q := target.Query()
	q.Set("page", strconv.Itoa(page))
	q.Set("include_adult", "false")
	if provider > 0 {
		q.Set("watch_region", region)
		q.Set("with_watch_providers", strconv.Itoa(provider))
		q.Set("with_watch_monetization_types", "flatrate")

	}
	if strings.TrimSpace(query) != "" {
		q.Set("query", strings.TrimSpace(query))
	}
	today := time.Now().UTC()
	f.apply(q, kind, path[0] == "discover", today)
	target.RawQuery = q.Encode()
	return t.titlePage(ctx, token, target, kind, query, page, f)
}
func (t tmdb) titlePage(ctx context.Context, token string, target *url.URL, kind, query string, page int, f filters) (contract.SearchResult, error) {
	today := time.Now().UTC()
	var raw struct {
		Results    []tmdbMedia `json:"results"`
		TotalPages int         `json:"total_pages"`
	}
	if err := t.get(ctx, token, target, &raw); err != nil {
		return contract.SearchResult{}, err
	}
	if raw.Results == nil || len(raw.Results) > 100 {
		return contract.SearchResult{}, failure(503, "Invalid metadata provider response")
	}
	out := contract.SearchResult{Items: []contract.Media{}, Page: page, TotalPages: min(max(raw.TotalPages, 0), 500)}
	for _, item := range raw.Results {
		k := kind
		if kind == "all" {
			switch item.MediaType {
			case "movie":
				k = "movie"
			case "tv":
				k = "series"
			default:
				continue
			}
		}
		if media, ok := item.media(k); ok && f.matches(media, item.GenreIDs, today.Format(time.DateOnly)) {
			out.Items = append(out.Items, media)
		}
	}
	if query != "" {
		// Preserve upstream relevance within each rank.
		term := strings.ToLower(query)
		rank := func(title string) int {
			title = strings.ToLower(title)
			switch {
			case title == term:
				return 0
			case strings.HasPrefix(title, term):
				return 1
			default:
				return 2
			}
		}
		slices.SortStableFunc(out.Items, func(a, b contract.Media) int { return rank(a.Title) - rank(b.Title) })
	}
	return out, nil
}
func (t tmdb) detail(ctx context.Context, token, kind string, id int) (contract.Media, error) {
	return t.detailRegion(ctx, token, kind, id, "")
}
func (t tmdb) detailRegion(ctx context.Context, token, kind string, id int, region string) (contract.Media, error) {
	return t.detailWithWindow(ctx, token, kind, id, region, nil)
}
func (t tmdb) detailWithWindow(ctx context.Context, token, kind string, id int, region string, window *contract.MovieWindow) (contract.Media, error) {
	if region != "" && (kind != "movie" || !watchRegionPattern.MatchString(region)) {
		return contract.Media{}, failure(400, "Choose a two-letter movie region")
	}
	if !validKind(kind) || id < 1 || id > 2147483647 {
		return contract.Media{}, failure(400, "Invalid title")
	}
	var raw tmdbMedia
	target := t.base.JoinPath(providerKind(kind), strconv.Itoa(id))
	if region != "" || window != nil {
		target.RawQuery = "append_to_response=release_dates"
	}
	if kind == "series" {
		q := target.Query()
		q.Set("append_to_response", "external_ids")
		target.RawQuery = q.Encode()
	}
	if err := t.get(ctx, token, target, &raw); err != nil {
		return contract.Media{}, err
	}
	if media, ok := raw.media(kind); ok && media.TMDBID == id {
		if region != "" {
			media.DateRegion = region
			media.MovieDates = raw.Regional.windows(region)
		}
		if window != nil {
			media.SearchWindow = window
			for _, d := range raw.Regional.windows(window.Region) {
				if d.Type == window.Type {
					media.SearchDate = d.Date
				}
			}
		}
		if kind == "series" {
			for _, season := range raw.Seasons {
				if season.Number == nil {
					continue
				}
				if *season.Number == 0 {
					media.HasSpecials = true
				}
				if *season.Number > 0 && *season.Number <= 999 {
					media.SeasonNumbers = append(media.SeasonNumbers, *season.Number)
				}
			}
			slices.Sort(media.SeasonNumbers)
			media.SeasonNumbers = slices.Compact(media.SeasonNumbers)
			if raw.Seasons == nil {
				for n := 1; n <= media.SeasonCount; n++ {
					media.SeasonNumbers = append(media.SeasonNumbers, n)
				}
			}
		} else if c := raw.Collection; c != nil && c.ID > 0 && c.ID <= 2147483647 {
			media.CollectionID = c.ID
			media.CollectionName = shorten(c.Name, 180)
		}
		return media, nil
	}
	return contract.Media{}, failure(404, "Title not found")
}

func (t tmdb) related(ctx context.Context, token, kind string, id int, list string, page int) (contract.SearchResult, error) {
	var out contract.SearchResult
	if !validKind(kind) || id < 1 || id > 2147483647 || page < 1 || page > 500 || (list != "similar" && list != "recommendations") {
		return out, failure(400, "Invalid related title query")
	}
	target := t.base.JoinPath(providerKind(kind), strconv.Itoa(id), list)
	q := target.Query()
	q.Set("page", strconv.Itoa(page))
	q.Set("include_adult", "false")
	target.RawQuery = q.Encode()
	var raw struct {
		Results    []tmdbMedia `json:"results"`
		TotalPages int         `json:"total_pages"`
	}
	if err := t.get(ctx, token, target, &raw); err != nil {
		return out, err
	}
	if raw.Results == nil || len(raw.Results) > 100 {
		return out, failure(503, "Invalid metadata provider response")
	}
	out = contract.SearchResult{Page: page, TotalPages: min(max(raw.TotalPages, 0), 500), Items: []contract.Media{}}
	seen := map[int]bool{id: true}
	for _, m := range raw.Results {
		if seen[m.ID] || m.ID > 2147483647 || m.MediaType != "" && m.MediaType != providerKind(kind) {
			continue
		}
		if v, ok := m.media(kind); ok {
			seen[m.ID] = true
			out.Items = append(out.Items, v)
		}
	}
	return out, nil
}
