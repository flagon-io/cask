package medianame

import "testing"

func TestEpisode(t *testing.T) {
	for _, name := range []string{"Test.s01e02.mkv", "S1E2 - Pilot.mp4", "Test - S01E02.1080p.WEB.mkv", "S01E02_2160p.webm"} {
		if season, ep, has, ok := Episode(name); !has || !ok || season != 1 || ep != 2 {
			t.Error(name)
		}
	}
	for _, name := range []string{"S01E02e03.mkv", "S01E02-03.mkv", "S01E02-E03.mkv", "S01E02.S01E03.mkv", "S01E02.sample.mkv", "S01E02.1x03.mkv", "S01E02+03.mkv"} {
		if _, _, has, ok := Episode(name); !has || ok {
			t.Error(name)
		}
	}
	if _, _, has, ok := Episode("video.mp4"); has || ok {
		t.Fatal("unlabelled")
	}
}

func TestCombined(t *testing.T) {
	for _, v := range []string{"Show.S01E01E02E03.WEB.mkv", "Show.s1e1-03.mkv", "Show.S01E01-E03.1080p"} {
		s, ok := Combined(v)
		if !ok || s.Season != 1 || s.First != 1 || s.Last != 3 || s.Prefix != "Show" {
			t.Fatal(v, s)
		}
		if _, _, _, single := Episode(v); single {
			t.Fatal("also accepted as single", v)
		}
	}
	for _, v := range []string{"S01E01E03", "S01E01-03E04", "S01E01-E09", "S01E00-E02", "S01E01-02-03", "S01E03-E02", "S01E01-E02.sample", "S01E01E02.S02E04", "S00E01-02", "S01E02-02", "S01E01E02E02", "S01E01.1080p", "S01E01-1080p", "S01E01-E02+03", "S01E01E02 Extras", "Show S01E01E02 2x03"} {
		if _, ok := Combined(v); ok {
			t.Fatal(v)
		}
	}
}

func TestAlternateNumbering(t *testing.T) {
	for _, name := range []string{"Show.1x02.1080p", "Show_01X02_1080p", "Show.s1e2.1080p"} {
		if sn, ep, has, exact := Episode(name); !has || !exact || sn != 1 || ep != 2 || EpisodeWords(name) != "show s01e02 1080p" {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"Show.1920x1080.mkv", "16x9.mkv", "Show.1x2.mkv", "AV1x02.mkv"} {
		if _, _, has, _ := Episode(name); has {
			t.Fatal(name)
		}
	}
	for _, name := range []string{"Show.1x02.1x03.mkv", "Show.1x02x03", "1x02-03", "1x02.S01E02", "1x02.S01E02E03", "Show.1x02_sample.mkv", "Show.S01.1x02", "Show.1x00", "1x02.Complete", "1x02.Extras"} {
		if _, _, has, exact := Episode(name); !has || exact {
			t.Fatal(name)
		}
		if _, ok := Combined(name); ok {
			t.Fatal("accepted compound", name)
		}
	}
}
