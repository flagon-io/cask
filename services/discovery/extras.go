package discovery

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func creditDate(raw string) string {
	if _, err := time.Parse(time.DateOnly, raw); err == nil {
		return raw
	}
	return ""
}

func (t tmdb) person(ctx context.Context, token string, id int) (contract.PersonDetails, error) {
	var out contract.PersonDetails
	if id < 1 || id > 2147483647 {
		return out, failure(400, "Invalid person")
	}
	var raw struct {
		ID                                  int
		Adult                               bool
		Name, Biography, Birthday, Deathday string
		Birthplace                          string `json:"place_of_birth"`
		Department                          string `json:"known_for_department"`
		Profile                             string `json:"profile_path"`
	}
	if err := t.get(ctx, token, t.base.JoinPath("person", strconv.Itoa(id)), &raw); err != nil {
		return out, err
	}
	if raw.ID != id || raw.Adult || strings.TrimSpace(raw.Name) == "" {
		return out, failure(404, "Person not found")
	}
	out.ID = id
	out.Name = shorten(strings.TrimSpace(raw.Name), 150)
	out.Biography = shorten(strings.TrimSpace(raw.Biography), 8000)
	out.Birthday = creditDate(raw.Birthday)
	out.Deathday = creditDate(raw.Deathday)
	out.Birthplace = shorten(strings.TrimSpace(raw.Birthplace), 200)
	out.Department = shorten(strings.TrimSpace(raw.Department), 80)
	if posterPath.MatchString(raw.Profile) {
		out.Portrait = "https://image.tmdb.org/t/p/w185" + raw.Profile
	}
	return out, nil
}

var videoID = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func (t tmdb) trailers(ctx context.Context, token, kind string, id int) (contract.TitleTrailers, error) {
	var out contract.TitleTrailers
	if !validKind(kind) || id < 1 || id > 2147483647 {
		return out, failure(400, "Invalid title")
	}
	var raw struct {
		ID      int
		Results []struct {
			Name, Key, Site, Type string
			Official              bool
			Published             string `json:"published_at"`
		}
	}
	if err := t.get(ctx, token, t.base.JoinPath(providerKind(kind), strconv.Itoa(id), "videos"), &raw); err != nil {
		return out, err
	}
	if raw.ID != id || raw.Results == nil {
		return out, failure(503, "Invalid video listing")
	}
	out.Items = []contract.Trailer{}
	seen := map[string]bool{}
	for _, v := range raw.Results {
		if !v.Official || v.Site != "YouTube" || !videoID.MatchString(v.Key) || v.Type != "Trailer" && v.Type != "Teaser" || seen[v.Key] {
			continue
		}
		seen[v.Key] = true
		item := contract.Trailer{VideoID: v.Key, Name: shorten(cmp.Or(strings.TrimSpace(v.Name), v.Type), 160), Type: v.Type}
		if date, err := time.Parse(time.RFC3339, v.Published); err == nil {
			item.Published = date.UTC().Format(time.DateOnly)
		}
		out.Items = append(out.Items, item)
	}
	slices.SortStableFunc(out.Items, func(a, b contract.Trailer) int {
		if a.Type != b.Type {
			if a.Type == "Trailer" {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.Published, a.Published)
	})
	out.Items = out.Items[:min(12, len(out.Items))]
	return out, nil
}
