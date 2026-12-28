package medianame

import "testing"

func TestDaily(t *testing.T) {
	for _, name := range []string{"Night.News.2024.02.29.1080p.WEB", "Night_News_2024_02_29.mkv", "Night News (2010) 2024-02-29.mp4", "Night News 2024 02 29"} {
		if _, ok := Daily(name, "Night News", "2010", "2024-02-29"); !ok {
			t.Error("rejected", name)
		}
	}
	for _, name := range []string{"Day.News.2024.02.29", "Night.News.2011.2024.02.29", "Night.News.2024.02.28", "Night.News.2024.02.29.2024.03.01", "Night.News.2024.02.29-30", "Night.News.2024.02.29.S01E04", "Night.News.2024.02.29.sample.mkv", "Night News 2024-02-29B", "Night News 2024-02-29 1x02", "Night News 2024-02-29 part 2", "Night News 2024-02-29 pack", "Night News 2024-02-29 1080p E12"} {
		if _, ok := Daily(name, "Night News", "2010", "2024-02-29"); ok {
			t.Error("accepted", name)
		}
	}
	if _, ok := Daily("Night News 2023-02-29", "Night News", "2010", "2023-02-29"); ok {
		t.Fatal("non-leap year")
	}
}

func TestDailyParts(t *testing.T) {
	if _, ok := DailyPart("News.2025.01.05.1080p", "News", "2021", "2025-01-05", 2); ok {
		t.Fatal("missing part")
	}
	for _, suffix := range []string{"Part.02.1080p.WEB", "Pt2.webm", "Part 2.mkv", "pt_02_720p"} {
		file := "News.2025.01.05." + suffix
		for _, part := range []int{0, 1, 2, 3} {
			if _, ok := DailyPart(file, "News", "2021", "2025-01-05", part); ok != (part == 2) {
				t.Fatal(file, part)
			}
		}
	}
	for _, suffix := range []string{"Part.20", "Part.2-3", "Part.2.Part.1", "Pt2.of.3", "Part.2.sample", "Part.2.S01E02", "Part.2.1080p.pt1", "1080p.Part.2"} {
		for _, part := range []int{0, 2} {
			if _, ok := DailyPart("News.2025.01.05."+suffix, "News", "2021", "2025-01-05", part); ok {
				t.Fatal(suffix, part)
			}
		}
	}
}
