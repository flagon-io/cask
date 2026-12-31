package acquisition

import (
	"slices"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func validCategories(primary int, extra []int) bool {
	if len(extra) > 7 || len(extra) > 0 && primary == 0 {
		return false
	}
	for i, id := range extra {
		if id < 1 || id > 9999999 || id == primary || slices.Contains(extra[:i], id) {
			return false
		}
	}
	return true
}

// Normalize the optional set before comparing revisions. A reordered list
// must not invalidate pinned automation or reset a feed cursor.
func sortedCategories(ids []int) []int {
	if len(ids) == 0 {
		return nil
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

func (c savedConnection) publicConnection() contract.AcquisitionConnection {
	c.SourceTags = slices.Clone(c.SourceTags)
	c.AdditionalMovieCategories = slices.Clone(c.AdditionalMovieCategories)
	c.AdditionalSeriesCategories = slices.Clone(c.AdditionalSeriesCategories)
	return c.AcquisitionConnection
}

func categoryIDs(primary int, extra []int) []int {
	if primary == 0 {
		return nil
	}
	return append([]int{primary}, extra...)
}

func (c savedConnection) categories(series bool) []int {
	if series {
		return categoryIDs(c.SeriesCategory, c.AdditionalSeriesCategories)
	}
	return categoryIDs(c.MovieCategory, c.AdditionalMovieCategories)
}
