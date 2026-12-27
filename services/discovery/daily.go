package discovery

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var dailyPartName = regexp.MustCompile(`\b(?:part|pt) ?(0?[1-9]|[1-9][0-9])\b`)

// Never infer part order from episode numbers or the order returned by
// the provider. Every same-date episode must have a unique explicit part.
func dailyIdentity(season contract.Season, m contract.Media) (int, bool) {
	if m.ReleaseDate == "" || m.SeasonNumber != season.Number {
		return 0, false
	}
	found, count, part := false, 0, 0
	seen := map[int]bool{}
	for _, ep := range season.Episodes {
		if ep.AirDate != m.ReleaseDate {
			continue
		}
		count++
		n := 0
		name := medianame.Words(ep.Name)
		if labels := dailyPartName.FindAllStringSubmatch(name, 2); len(labels) == 1 && strings.HasSuffix(name, labels[0][0]) {
			n, _ = strconv.Atoi(labels[0][1])
		}
		if seen[n] {
			return 0, false
		}
		seen[n] = true
		if ep.Number == m.EpisodeNumber {
			if found {
				return 0, false
			}
			part, found = n, true
		}
	}
	if count == 1 {
		return 0, found
	}
	for i := 1; i <= count; i++ {
		if !seen[i] {
			return 0, false
		}
	}
	return part, found
}

// Only use titles if the entire day is distinguishable. Refuse prefixes
// such as "Morning" and "Morning News" rather than guess at tag boundaries.
func dailyTitle(season contract.Season, m contract.Media) (string, int) {
	if m.SeasonNumber != season.Number {
		return "", 0
	}
	var names []string
	ids := map[int]bool{}
	var title string
	var id int
	for _, ep := range season.Episodes {
		if ep.AirDate != m.ReleaseDate {
			continue
		}
		name := medianame.Words(ep.Name)
		if ep.ProviderID < 1 || ids[ep.ProviderID] || utf8.RuneCountInString(ep.Name) >= 160 || !medianame.ValidDailyTitle(name) {
			return "", 0
		}
		ids[ep.ProviderID] = true
		names = append(names, name)
		if ep.Number == m.EpisodeNumber {
			title, id = name, ep.ProviderID
		}
	}
	if len(names) < 2 {
		return "", 0
	}
	slices.Sort(names)
	for i := 1; i < len(names); i++ {
		if strings.HasPrefix(names[i]+" ", names[i-1]+" ") {
			return "", 0
		}
	}
	return title, id
}

// Pin every episode that informs a manual decision, including unselected
// siblings. The provider can reorder a response without changing the day.
func dailyReview(series int, season contract.Season, date string) string {
	if date == "" || season.Number < 1 {
		return ""
	}
	var day []contract.Episode
	ids := map[int]bool{}
	for _, ep := range season.Episodes {
		if ep.AirDate != date {
			continue
		}
		if ep.ProviderID < 1 || ids[ep.ProviderID] || utf8.RuneCountInString(ep.Name) >= 160 {
			return ""
		}
		ids[ep.ProviderID] = true
		day = append(day, ep)
	}
	if len(day) < 2 || len(day) > 99 {
		return ""
	}
	slices.SortFunc(day, func(a, b contract.Episode) int { return a.Number - b.Number })
	m := contract.Media{SeasonNumber: season.Number, EpisodeNumber: day[0].Number, ReleaseDate: date}
	if _, ok := dailyIdentity(season, m); ok {
		return ""
	}
	if title, _ := dailyTitle(season, m); title != "" {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%d/%d/%s;", series, season.Number, date)
	for _, ep := range day {
		fmt.Fprintf(h, "%d/%d/%q;", ep.Number, ep.ProviderID, ep.Name)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func markDailyReviews(series int, season contract.Season) {
	counts := map[string]int{}
	for _, ep := range season.Episodes {
		counts[ep.AirDate]++
	}
	reviews := map[string]string{}
	for date, count := range counts {
		if count > 1 {
			reviews[date] = dailyReview(series, season, date)
		}
	}
	for i, ep := range season.Episodes {
		season.Episodes[i].DailyReview = reviews[ep.AirDate]
	}
}

func validDailyMapping(m contract.Media) bool {
	p := m.DailyMapping
	if p == nil {
		return true
	}
	if !m.Daily || m.EpisodeEnd != 0 || m.ReleaseDate == "" || !validBinding.MatchString(p.Review) || len(p.Order) < 2 || len(p.Order) > 99 || m.DailyPart < 1 || m.DailyPart > len(p.Order) || p.Order[m.DailyPart-1] != m.EpisodeNumber {
		return false
	}
	seen := map[int]bool{}
	for _, n := range p.Order {
		if n < 1 || n > 9999 || seen[n] {
			return false
		}
		seen[n] = true
	}
	return true
}

func matchesDailyMapping(season contract.Season, m contract.Media) bool {
	if !validDailyMapping(m) || m.DailyMapping == nil || season.Number != m.SeasonNumber || dailyReview(m.TMDBID, season, m.ReleaseDate) != m.DailyMapping.Review {
		return false
	}
	count := 0
	for _, ep := range season.Episodes {
		if ep.AirDate == m.ReleaseDate {
			if !slices.Contains(m.DailyMapping.Order, ep.Number) {
				return false
			}
			count++
		}
	}
	return count == len(m.DailyMapping.Order)
}

// A pinned provider ID without a title requires standard SxxEyy matching.
// Never derive parts from the order of an ambiguous day's broadcasts.
func numberedDaily(m contract.Media) bool {
	return m.Daily && m.DailyEpisodeID > 0 && m.DailyTitle == ""
}

func numberedDailyID(season contract.Season, m contract.Media) int {
	if season.Number != m.SeasonNumber || m.ReleaseDate == "" || m.EpisodeEnd != 0 {
		return 0
	}
	ids := map[int]bool{}
	numbers := map[int]bool{}
	id := 0
	for _, ep := range season.Episodes {
		if ep.AirDate != m.ReleaseDate {
			continue
		}
		if ep.ProviderID < 1 || ids[ep.ProviderID] || ep.Number < 1 || numbers[ep.Number] {
			return 0
		}
		ids[ep.ProviderID], numbers[ep.Number] = true, true
		if ep.Number == m.EpisodeNumber {
			id = ep.ProviderID
		}
	}
	if len(ids) < 2 && !numberedDaily(m) {
		return 0
	}
	for _, ep := range season.Episodes {
		if ep.AirDate != m.ReleaseDate && (ep.ProviderID == id || ep.Number == m.EpisodeNumber) {
			return 0
		}
	}
	return id
}

func setDailyPart(season contract.Season, m *contract.Media) bool {
	if m.DailyMapping != nil {
		return matchesDailyMapping(season, *m)
	}
	if numberedDaily(*m) {
		return numberedDailyID(season, *m) == m.DailyEpisodeID
	}
	m.DailyPart = 0
	m.DailyTitle, m.DailyEpisodeID = "", 0
	if !m.Daily || m.ReleaseDate == "" {
		return true
	}
	if m.EpisodeEnd > 0 {
		// A numbered range remains unambiguous when part names are
		// missing or out of order. Never infer a part range in that case.
		if m.SeasonNumber != season.Number || m.EpisodeEnd <= m.EpisodeNumber || m.EpisodeEnd-m.EpisodeNumber >= 8 {
			return false
		}
		count := 0
		for _, ep := range season.Episodes {
			if covers(*m, ep.Number) && ep.AirDate == m.ReleaseDate {
				count++
			}
		}
		if count != m.EpisodeEnd-m.EpisodeNumber+1 {
			return false
		}
		first, ok := dailyIdentity(season, *m)
		if !ok || first == 0 {
			return true
		}
		ep := *m
		for n := m.EpisodeNumber + 1; n <= m.EpisodeEnd; n++ {
			ep.EpisodeNumber = n
			if part, ok := dailyIdentity(season, ep); !ok || part != first+n-m.EpisodeNumber {
				return true
			}
		}
		m.DailyPart = first
		return true
	}
	var ok bool
	m.DailyPart, ok = dailyIdentity(season, *m)
	if !ok {
		m.DailyTitle, m.DailyEpisodeID = dailyTitle(season, *m)
	}
	if !ok && m.DailyTitle == "" {
		m.DailyEpisodeID = numberedDailyID(season, *m)
	}
	return ok || m.DailyEpisodeID != 0
}
