package medianame

import "testing"

func TestEditionFolderAgreement(t *testing.T) {
	const file = "Film.2025.Extended.1080p.mkv"
	for _, folder := range []string{"Film (2025) Extended Edition", "Extended", "Film (2025)", "Extended/Film (2025) Extended"} {
		if DetectedEdition(folder+"/"+file, "Film", "2025") != "extended" {
			t.Error("missed edition", folder)
		}
	}
	for _, name := range []string{"Theatrical/" + file, "Extras/" + file, "Final Cut/Extended/" + file, "IMAX Extended/" + file, "Extended/Film.2025.mkv", "Film.2025.Extended.IMAX.mkv", "Film.2025.Not.Extended.mkv"} {
		if DetectedEdition(name, "Film", "2025") != "" || EditionPath(name, "Film", "2025", "extended") {
			t.Error("conflicting or missing edition", name)
		}
	}
}

func TestServerEditionFormats(t *testing.T) {
	for _, label := range []string{"Extended Edition [1080p]", "4K HDR10 HEVC - Extended", "Extended (720p AVC)"} {
		if EditionID(label) != "extended" {
			t.Error(label)
		}
	}
	for _, label := range []string{"1080p Extended 2160p", "Extended Theatrical 1080p", "Film 2025 Extended", "1080p Extras Extended", "Unrated/Extended 1080p", "1080p Unknown Extended"} {
		if EditionID(label) != "" {
			t.Error(label)
		}
	}
}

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
