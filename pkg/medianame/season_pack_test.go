package medianame

import "testing"

func TestSeasonPackLabelNeverIdentifiesOneFile(t *testing.T) {
	for _, label := range []string{"S01E01-E05", "S01E01-05", "S1E1—5", "S1E1–05", "S1E1 - S01E05"} {
		name := "A.Show." + label + ".1080p.mkv"
		if span, ok := SeasonPackLabel(name); !ok || span.Season != 1 || span.First != 1 || span.Last != 5 || span.Prefix != "A.Show" || span.Suffix != "1080p.mkv" {
			t.Errorf("wrong range for %q: %+v", name, span)
		}
		if _, _, labelled, exact := Episode(name); !labelled || exact {
			t.Errorf("ambiguous pack accepted as single video: %q", name)
		}
	}
}
