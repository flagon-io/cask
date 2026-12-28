package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

const DefaultTVMazeURL = "https://api.tvmaze.com"

// ConfigureTVMaze is called at startup. No requests are made until an
// administrator opts into the provider for a series.
func (s *Service) ConfigureTVMaze(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid TVmaze base URL")
	}
	s.mazeBase = u
	return nil
}

type mazeEpisode struct {
	ID       int
	Season   int
	Number   int
	Name     string
	Type     string
	Airdate  string
	Airtime  string
	Airstamp string
	Links    struct{ Show struct{ Href string } } `json:"_links"`
}
type mazeShow struct {
	ID        int
	Externals struct {
		TVDB int `json:"thetvdb"`
	}
	Embedded struct{ Episodes []mazeEpisode } `json:"_embedded"`
}

func mazeUnavailable() error { return failure(503, "TVmaze schedule unavailable. Try again later.") }
func mazeConflict() error {
	return failure(409, "Cannot confirm the TVmaze broadcast. Check the episode identity and air date.")
}

// Use a separate unauthenticated request. The TMDB transport has a bounded
// timeout and disables automatic redirects. Never forward the TMDB token.
func (s *Service) mazeGet(ctx context.Context, target *url.URL, out any, limit int64) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return 0, mazeUnavailable()
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Cask/early-alpha")
	res, err := s.provider.client.Do(req)
	if err != nil {
		return 0, mazeUnavailable()
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return 0, mazeConflict()
	}
	if out == nil && res.StatusCode == http.StatusMovedPermanently {
		loc, err := res.Location()
		if err != nil {
			return 0, mazeConflict()
		}
		id, err := strconv.Atoi(loc.Path[strings.LastIndex(loc.Path, "/")+1:])
		if err != nil || id < 1 || loc.String() != s.mazeBase.JoinPath("shows", strconv.Itoa(id)).String() {
			return 0, mazeConflict()
		}
		return id, nil
	}
	if res.StatusCode != http.StatusOK || out == nil {
		return 0, mazeUnavailable()
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(b)) > limit || json.Unmarshal(b, out) != nil {
		return 0, mazeUnavailable()
	}
	return 0, nil
}

func (s *Service) mazeSchedule(ctx context.Context, m contract.Media) (mazeShow, error) {
	var show mazeShow
	if s.mazeBase == nil || m.TVDBID < 1 {
		return show, mazeConflict()
	}
	id := m.TVMazeID
	if id == 0 {
		lookup := s.mazeBase.JoinPath("lookup", "shows")
		lookup.RawQuery = "thetvdb=" + strconv.Itoa(m.TVDBID)
		found, err := s.mazeGet(ctx, lookup, nil, 0)
		if err != nil {
			return show, err
		}
		id = found
	}
	target := s.mazeBase.JoinPath("shows", strconv.Itoa(id))
	target.RawQuery = "embed=episodes"
	if _, err := s.mazeGet(ctx, target, &show, 16<<20); err != nil {
		return mazeShow{}, err
	}
	if show.ID != id || show.Externals.TVDB != m.TVDBID || show.Embedded.Episodes == nil {
		return mazeShow{}, mazeConflict()
	}
	return show, nil
}

func broadcastMessage(m contract.Media) string {
	if m.BroadcastAt == "" {
		return "No broadcast time. Search after " + releaseInstant(m).Format(time.RFC3339)
	}
	return "TVmaze broadcast scheduled for " + m.BroadcastAt
}

// TMDB sometimes decorates distinct consecutive titles with (1) and (2).
// Only ignore that annotation for a verified pair, never for reused titles.
func (ep mazeEpisode) scheduleName(name string, season contract.Season) string {
	if medianame.Words(name) == medianame.Words(ep.Name) {
		return name
	}
	base, other, suffix := strings.TrimSuffix(name, " (1)"), ep.Number+1, " (2)"
	if base == name {
		base, other, suffix = strings.TrimSuffix(name, " (2)"), ep.Number-1, " (1)"
	}
	if base == name || medianame.Words(base) != medianame.Words(ep.Name) {
		return name
	}
	var id, peer int
	for _, row := range season.Episodes {
		plain := strings.TrimSuffix(strings.TrimSuffix(row.Name, " (1)"), " (2)")
		if row.Number == ep.Number {
			id = row.ProviderID
			continue
		}
		if medianame.Words(plain) == medianame.Words(base) {
			return name
		}
		if row.Number == other && strings.HasSuffix(row.Name, suffix) && medianame.Words(plain) != "" {
			peer = row.ProviderID
		}
	}
	if id > 0 && peer > 0 && id != peer {
		return base
	}
	return name
}

func (ep mazeEpisode) apply(m *contract.Media, name string) bool {
	if ep.ID < 1 || m.TVMazeEpisodeID != 0 && ep.ID != m.TVMazeEpisodeID || ep.Type != "regular" || ep.Season != m.SeasonNumber || ep.Number != m.EpisodeNumber ||
		ep.Airdate != m.ReleaseDate || medianame.Words(name) == "" || medianame.Words(name) != medianame.Words(ep.Name) {
		return false
	}
	wall, err := time.Parse("2006-01-02 15:04", ep.Airdate+" "+ep.Airtime)
	at, parseErr := time.Parse(time.RFC3339, ep.Airstamp)
	if m.AllowDateOnly && ep.Airtime == "" {
		date, e := time.Parse(time.DateOnly, ep.Airdate)
		if e != nil || parseErr != nil || at.Before(date.Add(-14*time.Hour)) || !at.Before(date.Add(36*time.Hour)) {
			return false
		}
		m.TVMazeEpisodeID, m.BroadcastAt = ep.ID, ""
		return true
	}
	delta := wall.Sub(at)
	if err != nil || parseErr != nil || delta < -12*time.Hour || delta > 14*time.Hour || delta%(15*time.Minute) != 0 {
		return false
	}
	m.TVMazeEpisodeID = ep.ID
	m.BroadcastAt = at.UTC().Format(time.RFC3339)
	return true
}

func (show mazeShow) assign(m *contract.Media, name string, season contract.Season) {
	if show.ID == 0 || show.ID != m.TVMazeID {
		return
	}
	var match *mazeEpisode
	for i := range show.Embedded.Episodes {
		ep := &show.Embedded.Episodes[i]
		if ep.Season == m.SeasonNumber && ep.Number == m.EpisodeNumber {
			if match != nil {
				return
			}
			match = ep
		}
	}
	if match != nil {
		match.apply(m, match.scheduleName(name, season))
	}
}

func (s *Service) refreshBroadcast(ctx context.Context, m *contract.Media, season contract.Season) error {
	if s.mazeBase == nil {
		return mazeUnavailable()
	}
	fresh, err := s.provider.detail(ctx, s.token(), "series", m.TMDBID)
	if err != nil || fresh.TVDBID != m.TVDBID {
		return mazeConflict()
	}
	show := s.mazeBase.JoinPath("shows", strconv.Itoa(m.TVMazeID))
	target := show.JoinPath("episodebynumber")
	target.RawQuery = url.Values{"season": {strconv.Itoa(m.SeasonNumber)}, "number": {strconv.Itoa(m.EpisodeNumber)}}.Encode()
	var ep mazeEpisode
	if _, err := s.mazeGet(ctx, target, &ep, 256<<10); err != nil {
		return err
	}
	if ep.Links.Show.Href != show.String() {
		return mazeConflict()
	}
	for _, row := range season.Episodes {
		if row.Number == m.EpisodeNumber && ep.apply(m, ep.scheduleName(row.Name, season)) {
			return nil
		}
	}
	return mazeConflict()
}

func validBroadcast(m contract.Media) bool {
	if m.TVMazeID == 0 {
		return !m.AllowDateOnly && m.BroadcastAt == "" && m.TVMazeEpisodeID == 0
	}
	if m.TVMazeID < 1 || m.TVDBID < 1 || m.Kind != "series" || m.AirTime != nil || m.EpisodeEnd != 0 || m.EpisodeNumber > 0 && m.SeasonNumber < 1 {
		return false
	}
	if m.BroadcastAt == "" {
		return m.TVMazeEpisodeID == 0 || m.AllowDateOnly && m.EpisodeNumber > 0 && m.TVMazeEpisodeID > 0 && !releaseInstant(m).IsZero()
	}
	at, err := time.Parse(time.RFC3339, m.BroadcastAt)
	return m.EpisodeNumber > 0 && m.TVMazeEpisodeID > 0 && err == nil && at.UTC().Format(time.RFC3339) == m.BroadcastAt
}

func broadcastDelay(now, at time.Time) time.Duration {
	return min(at.Sub(now), time.Hour+time.Duration(rand.IntN(90))*time.Second)
}
