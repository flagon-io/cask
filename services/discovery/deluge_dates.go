package discovery

import (
	"context"
	"path"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type delugeBroadcast struct {
	date, label string
	season      int
}

// A bare date needs a series and season inside the torrent. A loose video
// must identify the series itself. Never borrow a name from the save path.
func delugeAirDate(m contract.Media, file, relative string) (delugeBroadcast, bool) {
	var none delugeBroadcast
	if m.Kind != "series" || m.Daily || m.AbsoluteStart != 0 || m.EpisodeEnd != 0 || m.PackSpan != nil ||
		!movieYear.MatchString(m.Year) || conflictingDownload(relative, m) || medianame.AncillaryVideo(file) {
		return none, false
	}
	base := path.Base(file)
	if _, _, numbered, _ := medianame.Episode(base); numbered {
		return none, false
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	words := medianame.Words(stem)
	dates := assignmentDate.FindAllStringSubmatch(words, 2)
	if len(dates) != 1 {
		return none, false
	}
	date := strings.Join(dates[0][1:], "-")
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return none, false
	}
	n := delugeSeasonFolderNumber(m, file)
	title := medianame.Words(m.Title)
	if title == "" || n == 0 && file != base {
		return none, false
	}
	before, _, _ := strings.Cut(words, dates[0][0])
	switch strings.TrimSpace(before) {
	case "":
		if n == 0 {
			return none, false
		}
		stem = m.Title + "." + stem
	case title, title + " " + m.Year:
	default:
		return none, false
	}
	return delugeBroadcast{date: date, label: stem, season: n}, true
}

// Do not infer a broadcast order from TMDB ordering or episode numbers.
// Reuse daily search's explicit part and unique full title rules.
func (d delugeBroadcast) episode(list contract.Season, m contract.Media) (contract.Episode, bool) {
	var none, match contract.Episode
	counts := map[int]int{}
	var day []contract.Episode
	for _, ep := range list.Episodes {
		counts[ep.ProviderID]++
		if ep.AirDate == d.date {
			day = append(day, ep)
		}
	}
	if len(day) == 0 || len(day) > 99 {
		return none, false
	}
	m.SeasonNumber, m.ReleaseDate = list.Number, d.date
	list.Episodes = day
	for _, ep := range day {
		if ep.ProviderID <= 0 || counts[ep.ProviderID] != 1 || ep.Number < 1 {
			return none, false
		}
		m.EpisodeNumber = ep.Number
		part, ok := dailyIdentity(list, m)
		if ok {
			_, ok = medianame.DailyPart(d.label, m.Title, m.Year, d.date, part)
		} else if name, _ := dailyTitle(list, m); name != "" {
			_, ok = medianame.DailyNamed(d.label, m.Title, m.Year, d.date, name)
		}
		if ok {
			if match.Number != 0 {
				return none, false
			}
			match = ep
		}
	}
	return match, match.Number > 0
}

// A series-wide request with a loose file has no season hint. Inspect
// every regular season within the transfer review budget or skip it.
func (s *Service) regularSeasonNumbers(ctx context.Context, lineups map[int][]int, m contract.Media) ([]int, error) {
	numbers, cached := lineups[m.TMDBID]
	if !cached {
		current, err := s.provider.detail(ctx, s.token(), "series", m.TMDBID)
		if err != nil {
			return nil, err
		}
		if current.Title != m.Title || current.Year != m.Year || len(current.SeasonNumbers) > 12 ||
			current.SeasonCount != len(current.SeasonNumbers) {
			return nil, nil
		}
		numbers = current.SeasonNumbers
		if lineups != nil {
			lineups[m.TMDBID] = numbers
		}
	}
	return numbers, nil
}

func (s *Service) datedLineup(ctx context.Context, seasons, shared delugeSeasons, lineups map[int][]int, m contract.Media, date string) (contract.Season, error) {
	var found contract.Season
	numbers, err := s.regularSeasonNumbers(ctx, lineups, m)
	if err != nil {
		return found, err
	}
	for _, n := range numbers {
		list, err := s.delugeSeason(ctx, seasons, shared, m.TMDBID, n)
		if err != nil {
			return contract.Season{}, err
		}
		if len(list.Episodes) == 0 {
			return contract.Season{}, nil
		}
		for _, ep := range list.Episodes {
			if ep.AirDate != date {
				continue
			}
			if found.Number != 0 {
				return contract.Season{}, nil
			}
			found = list
			break
		}
	}
	return found, nil
}

func delugeDateIdentity(m contract.Media, ep contract.Episode, whole bool) string {
	return assignmentDigest("deluge-air-date", whole, assignmentIdentity(m, ep))
}

func (s *Service) datedDelugeEpisode(ctx context.Context, seasons delugeSeasons, lineups map[int][]int, st delugeScope, candidate delugeCandidate, d delugeBroadcast, now time.Time) (contract.Request, contract.Episode, string, error) {
	r := candidate.request
	var none contract.Episode
	if st.automatic && !st.matchDates || candidate.newJob && r.Season != nil && *r.Season == 0 ||
		!candidate.newJob && (r.Media.SeasonNumber == 0 || r.Media.ReleaseDate != d.date) {
		return r, none, "", nil
	}
	n := d.season
	if n == 0 {
		if !candidate.newJob {
			n = r.Media.SeasonNumber
		} else if r.Season != nil {
			n = *r.Season
		}
	}
	var list contract.Season
	var err error
	if n == 0 {
		list, err = s.datedLineup(ctx, seasons, st.watchSeasons, lineups, r.Media, d.date)
	} else {
		if candidate.newJob && st.direct == nil && !seasonRequested(r, n) || !candidate.newJob && r.Media.SeasonNumber != n {
			return r, none, "", nil
		}
		list, err = s.delugeSeason(ctx, seasons, st.watchSeasons, r.Media.TMDBID, n)
	}
	if err != nil || list.Number < 1 {
		return r, none, "", err
	}
	ep, ok := d.episode(list, r.Media)
	if !ok {
		return r, none, "", nil
	}
	r, ok = st.matchProviderEpisode(candidate, list.Number, ep, now)
	if !ok {
		return r, none, "", nil
	}
	return r, ep, delugeDateIdentity(r.Media, ep, n == 0), nil
}
