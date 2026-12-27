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

func TestDailyRange(t *testing.T) {
	for _, tc := range []struct {
		name string
		part int
		ok   bool
	}{
		{"Parts.01-02", 1, true}, {"Pt1-Pt2", 1, true}, {"Part.2-3", 2, true}, {"S01E07E08", 0, true}, {"S01E07-E08", 1, true},
		{"Parts.01-02", 0, false}, {"Parts.1-2.3", 1, false}, {"Part.1-2.Part.3", 1, false}, {"Parts.1-2.S01E07", 1, false},
		{"Part.1", 1, false}, {"Part.1-3", 1, false}, {"S01E07-E09", 0, false}, {"S02E07E08", 0, false}, {"S01E07E08.Pt2", 1, false}, {"S01E07E08.2025.01.03", 0, false},
	} {
		name := "News.2025.01.02." + tc.name + ".1080p.webm"
		if _, ok := DailyRelease(name, "News", "2001", "2025-01-02", tc.part, 1, 7, 8); ok != tc.ok {
			t.Fatal(tc)
		}
		if _, ok := DailyPart(name, "News", "2001", "2025-01-02", 1); ok && tc.ok {
			t.Fatal("single part matched", tc)
		}
	}
}

func TestDailyNamed(t *testing.T) {
	for _, tc := range []struct {
		file string
		ok   bool
	}{
		{"News.2025-01-02.Morning.Report.webm", true}, {"News 2001 2025.01.02 Morning Report WEB-DL 1080p", true},
		{"News.2025.01.02.Evening.Report.1080p", false}, {"News.2025.01.02.Morning.Report.Extra.1080p", false},
		{"News.2025.01.02.Morning.Report.1080p.Part.1", false}, {"News.2025.01.02.Morning.Report.S02E08", false},
		{"News.2025.01.02.1080p", false}, {"News.2025.01.03.Morning.Report.mkv", false}, {"Another.News.2025.01.02.Morning.Report.mkv", false},
	} {
		if _, ok := DailyNamed(tc.file, "News", "2001", "2025-01-02", "morning report"); ok != tc.ok {
			t.Fatal(tc)
		}
	}
	if _, ok := DailyNamed("News.2025.01.02.朝の便り.1080p", "News", "2001", "2025-01-02", "朝の便り"); !ok {
		t.Fatal("unicode title")
	}
}
