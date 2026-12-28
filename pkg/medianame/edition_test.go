package medianame

import "testing"

func TestMovieEditions(t *testing.T) {
	for _, tc := range []struct{ id, label string }{
		{"directors_cut", "Director's Cut"}, {"directors_cut", "Directors.Cut"}, {"extended", "Extended Edition"}, {"theatrical", "Theatrical.Cut"}, {"final_cut", "Final Cut"}, {"unrated", "Unrated"},
	} {
		if !EditionFile("A.Film.2021."+tc.label+".1080p.webm", "A Film", "2021", tc.id) {
			t.Error(tc)
		}
		if LibraryEdition("Example {edition-"+EditionLabel(tc.id)+"}.mkv") != tc.id {
			t.Fatal(tc.id)
		}
	}
	for _, file := range []string{"Other.2021.Extended.mkv", "A.Film.2022.Extended.mkv", "A.Film.2021.mkv", "A.Film.2021.NotExtended.mkv", "A.Film.2021.Extended.Theatrical.mp4", "A.Film.2021.Extended.Sample.webm", "A.Film.2021.Extended.Trailer.mp4", "A.Film.2021.Extended/film.mkv"} {
		if EditionFile(file, "A Film", "2021", "extended") {
			t.Fatal(file)
		}
	}
	if ValidEdition("series", "extended") || ValidEdition("movie", "unknown") || EditionFile("Extended.2021.1080p.mkv", "Extended", "2021", "extended") {
		t.Fatal("invalid edition")
	}
}
