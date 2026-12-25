package discovery

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/discovery/contract"
)

type creditPerson struct {
	ID                   int
	Name, Character, Job string
	Adult                bool
	Profile              string `json:"profile_path"`
	Roles                []struct{ Character string }
	Jobs                 []struct{ Job string }
}

func contributors(people []creditPerson) []contract.Contributor {
	out := []contract.Contributor{}
	seen := make(map[int]bool)
	for _, p := range people {
		name := strings.TrimSpace(p.Name)
		if p.ID < 1 || p.ID > 2147483647 || seen[p.ID] || p.Adult || name == "" {
			continue
		}
		seen[p.ID] = true
		role := cmp.Or(p.Character, p.Job)
		if len(p.Roles) > 0 {
			role = p.Roles[0].Character
		} else if len(p.Jobs) > 0 {
			role = p.Jobs[0].Job
		}
		v := contract.Contributor{ID: p.ID, Name: shorten(name, 150), Role: shorten(strings.TrimSpace(role), 150)}
		if posterPath.MatchString(p.Profile) {
			v.Portrait = "https://image.tmdb.org/t/p/w185" + p.Profile
		}
		out = append(out, v)
		if len(out) == 100 {
			break
		}
	}
	return out
}

func (t tmdb) credits(ctx context.Context, token, kind string, id int) (contract.TitleCredits, error) {
	var out contract.TitleCredits
	if !validKind(kind) || id < 1 || id > 2147483647 {
		return out, failure(400, "Invalid title")
	}
	endpoint := "credits"
	if kind == "series" {
		endpoint = "aggregate_credits"
	}
	var raw struct {
		ID         int
		Cast, Crew []creditPerson
	}
	if err := t.get(ctx, token, t.base.JoinPath(providerKind(kind), strconv.Itoa(id), endpoint), &raw); err != nil {
		return out, err
	}
	if raw.ID != id || raw.Cast == nil || raw.Crew == nil {
		return out, failure(503, "Invalid title credits")
	}
	// Put key creative roles ahead of production departments on long films.
	slices.SortStableFunc(raw.Crew, func(a, b creditPerson) int { return cmp.Compare(crewRank(a), crewRank(b)) })
	out.Cast = contributors(raw.Cast)
	out.Crew = contributors(raw.Crew)
	return out, nil
}

func crewRank(p creditPerson) int {
	job := p.Job
	if len(p.Jobs) > 0 {
		job = p.Jobs[0].Job
	}
	switch job {
	case "Director", "Creator":
		return 0
	case "Writer", "Screenplay", "Story":
		return 1
	case "Producer", "Executive Producer", "Director of Photography", "Original Music Composer":
		return 2
	}
	return 3
}

type filmCredit struct {
	tmdbMedia
	Popularity float64
}

func (t tmdb) filmography(ctx context.Context, token string, id, page int) (contract.SearchResult, error) {
	var out contract.SearchResult
	if id < 1 || id > 2147483647 || page < 1 || page > 500 {
		return out, failure(400, "Invalid person or page")
	}
	var raw struct {
		ID         int
		Cast, Crew []filmCredit
	}
	if err := t.get(ctx, token, t.base.JoinPath("person", strconv.Itoa(id), "combined_credits"), &raw); err != nil {
		return out, err
	}
	if raw.ID != id || raw.Cast == nil || raw.Crew == nil {
		return out, failure(503, "Invalid person credits")
	}
	titles := append(raw.Cast, raw.Crew...)
	slices.SortStableFunc(titles, func(a, b filmCredit) int { return cmp.Compare(b.Popularity, a.Popularity) })
	// A person can have multiple credits on a title. Movie and TV IDs overlap.
	type key struct {
		kind string
		id   int
	}
	seen := map[key]bool{}
	const size = 20
	out.Items = []contract.Media{}
	out.Page = page
	for _, m := range titles {
		kind := m.MediaType
		if kind == "tv" {
			kind = "series"
		} else if kind != "movie" {
			continue
		}
		k := key{kind, m.ID}
		if seen[k] || m.ID > 2147483647 {
			continue
		}
		media, ok := m.media(kind)
		if !ok {
			continue
		}
		if len(seen)/size == page-1 {
			out.Items = append(out.Items, media)
		}
		seen[k] = true
		if len(seen) == 500*size {
			break
		}
	}
	out.TotalPages = (len(seen) + size - 1) / size
	return out, nil
}
