package discovery

import (
	"regexp"
	"strconv"
	"strings"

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

func setDailyPart(season contract.Season, m *contract.Media) bool {
	m.DailyPart = 0
	if !m.Daily || m.ReleaseDate == "" {
		return true
	}
	var ok bool
	m.DailyPart, ok = dailyIdentity(season, *m)
	return ok
}
