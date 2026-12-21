package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

const DefaultTMDBURL = "https://api.themoviedb.org/3"

var posterPath = regexp.MustCompile(`^/[A-Za-z0-9_-]+\.(jpg|png|webp)$`)

type tmdb struct {
	base   *url.URL
	client *http.Client
}

type tmdbMedia struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	Name         string `json:"name"`
	ReleaseDate  string `json:"release_date"`
	FirstAirDate string `json:"first_air_date"`
	Overview     string `json:"overview"`
	Poster       string `json:"poster_path"`
	Adult        bool   `json:"adult"`
}

func newTMDB(raw string) (tmdb, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return tmdb{}, errors.New("invalid TMDB base URL")
	}
	return tmdb{u, &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (t tmdb) get(ctx context.Context, token string, target *url.URL, out any) error {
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
	const max = 2 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, max+1))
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
	if len(date) >= 4 {
		if year, e := strconv.Atoi(date[:4]); e == nil && year >= 1000 && year <= 9999 {
			v.Year = date[:4]
		}
	}
	if posterPath.MatchString(m.Poster) {
		v.PosterURL = "https://image.tmdb.org/t/p/w342" + m.Poster
	}
	return v, true
}
func (t tmdb) search(ctx context.Context, token, kind, query string, page int) (contract.SearchResult, error) {
	if !validKind(kind) || len(query) > 200 || page < 1 || page > 500 {
		return contract.SearchResult{}, failure(400, "Invalid search")
	}
	path := []string{"search", providerKind(kind)}
	if strings.TrimSpace(query) == "" {
		path = []string{providerKind(kind), "popular"}
	}
	target := t.base.JoinPath(path...)
	q := target.Query()
	q.Set("page", strconv.Itoa(page))
	q.Set("include_adult", "false")
	if strings.TrimSpace(query) != "" {
		q.Set("query", strings.TrimSpace(query))
	}
	target.RawQuery = q.Encode()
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
		if media, ok := item.media(kind); ok {
			out.Items = append(out.Items, media)
		}
	}
	return out, nil
}
func (t tmdb) detail(ctx context.Context, token, kind string, id int) (contract.Media, error) {
	if !validKind(kind) || id < 1 || id > 2147483647 {
		return contract.Media{}, failure(400, "Invalid title")
	}
	var raw tmdbMedia
	if err := t.get(ctx, token, t.base.JoinPath(providerKind(kind), strconv.Itoa(id)), &raw); err != nil {
		return contract.Media{}, err
	}
	if media, ok := raw.media(kind); ok && media.TMDBID == id {
		return media, nil
	}
	return contract.Media{}, failure(404, "Title not found")
}
