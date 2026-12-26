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
