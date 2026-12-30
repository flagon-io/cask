package medianame

import "testing"

func TestBoxTitleKey(t *testing.T) {
	key := BoxTitleKey(2, "A New Beginning")
	if key == "" || BoxFileKey("The Show/Season 02/a.new-beginning.webm") != key || BoxFileKey("S2/A New Beginning.mp4") != key || BoxFileKey("S03/A New Beginning.mkv") == key {
		t.Fatal("title or season mismatch")
	}
	for _, name := range []string{"A New Beginning.mkv", "Extras/Season 02/Sample.webm", "S02/123.mkv", "S02/Unknown.mkv", "Season 2/Episode 3.webm", "S02/S02E01.mkv", "S02/S02E01-E02.mkv", "S02/A.S02E03.Part.1.webm", "Season 2/TBA.mp4", "Season 2/2020-01-01.mkv", "S02/1080p.mkv", "Season 0/Title.mkv"} {
		if BoxFileKey(name) != "" {
			t.Error("ambiguous label", name)
		}
	}
}
