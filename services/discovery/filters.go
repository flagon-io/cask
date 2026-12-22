package discovery

import (
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

type filters struct {
	release, sort       string
	year, genre, rating int
}

func (f filters) valid() bool {
	return (f.year == 0 || f.year >= 1000) && slices.Contains([]string{"", "released", "upcoming", "all"}, f.release) && slices.Contains([]string{"", "popular", "newest", "rating"}, f.sort)
}
func (f filters) filtered() bool {
	return f.release == "released" || f.release == "upcoming" || f.year != 0 || f.genre != 0 || f.rating != 0 || f.sort == "newest" || f.sort == "rating"
}

func (f filters) apply(q url.Values, kind string, discover bool, today time.Time) {
	date, year := "primary_release_date", "primary_release_year"
	if kind == "series" {
		date, year = "first_air_date", "first_air_date_year"
	}
	if f.year != 0 && kind != "all" {
		q.Set(year, strconv.Itoa(f.year))
	}
	if !discover {
		return
	}
	switch f.release {
	case "released":
		q.Set(date+".lte", today.Format(time.DateOnly))
	case "upcoming":
		q.Set(date+".gte", today.AddDate(0, 0, 1).Format(time.DateOnly))
	}
	if f.genre > 0 {
		q.Set("with_genres", strconv.Itoa(f.genre))
	}
	if f.rating > 0 {
		q.Set("vote_average.gte", strconv.Itoa(f.rating))
	}
	order := "popularity.desc"
	switch f.sort {
	case "rating":
		order = "vote_average.desc"
		q.Set("vote_count.gte", "100")
	case "newest":
		order = date + ".desc"
	}
	q.Set("sort_by", order)
}

// Title search lacks Discover's date, genre and rating parameters.
// Check every result, including those with missing dates.
func (f filters) matches(m contract.Media, genres []int, today string) bool {
	if f.release == "released" && (m.ReleaseDate == "" || m.ReleaseDate > today) {
		return false
	}
	if f.release == "upcoming" && m.ReleaseDate <= today {
		return false
	}
	return (f.year == 0 || m.Year == strconv.Itoa(f.year)) && (f.genre == 0 || slices.Contains(genres, f.genre)) && m.Rating >= float64(f.rating)
}
