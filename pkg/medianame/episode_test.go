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
