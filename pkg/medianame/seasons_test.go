package medianame

import (
	"slices"
	"testing"
)

func TestSeasonList(t *testing.T) {
	for label, want := range map[string][]int{
		"S02-S04 + S06":       {2, 3, 4, 6},
		"Seasons.6.and.2-4":   {2, 3, 4, 6},
		"S08 to S10, S01–S07": {1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		"S999+S001":           {1, 999},
		"S02-S04":             nil,
		"Seasons 1-10 and 11": nil,
		"S01+S02+S03+S04+S05+S06+S07+S08+S09+S10+S11": nil,
		"S02-S04+S04-S06": nil,
		"S06-S02 + S08":   nil,
		"S01+S03-S03":     nil,
		"S00+S02":         nil,
		"S03+S03":         nil,
		"S01+S02-S999":    nil,
	} {
		title, got, suffix := SeasonList("A.Show.2020." + label + ".1080p.WEB")
		if !slices.Equal(got, want) || want != nil && (title != "a show 2020" || suffix != "1080p web") {
			t.Errorf("%q returned %q %v %q, wanted %v", label, title, got, suffix, want)
		}
	}
}
