package adapter

import (
	"strconv"
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

func TestTorrentMainVideo(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target medianame.VideoTarget
		files  []string
		want   string
	}{
		{"movie", medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2024"}, []string{"Samples/clip.mkv", "Film.2024.1080p.webm", "Film-trailer.mp4", "Extras/Interview.m4v", "cover.jpg"}, "Film.2024.1080p.webm"},
		{"episode", medianame.VideoTarget{Season: 2, Episode: 3}, []string{"Show.S02E02.mp4", "Show/Trailers/Show.S02E03.mp4", "Show.S02E03.mkv", "Show.S02E03.Trailer.mp4"}, "Show.S02E03.mkv"},
		{"cut", medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2024", MovieEdition: "extended"}, []string{"Extras/Film.2024.Extended.mkv", "Film.2024.Extended.mkv", "Film.2024.Theatrical.mkv"}, "Film.2024.Extended.mkv"},
		{"sample only", medianame.VideoTarget{}, []string{"film.Sample.MKV", "samples/any.webm", "TRAILER.M4V"}, ""},
		{"two cuts", medianame.VideoTarget{}, []string{"Film.2024.1080p.webm", "Film.2024.Extended.mkv", "sample.mp4"}, ""},
		{"unlabelled extra", medianame.VideoTarget{}, []string{"movie.mkv", "clip.mp4"}, ""},
		{"opaque", medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2024"}, []string{"clip.webm", "sample.mp4"}, ""},
		{"different year", medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2024"}, []string{"Film.2023.mkv", "sample.mp4"}, ""},
		{"standalone episode", medianame.VideoTarget{}, []string{"Show.S02E04.mkv", "sample.mp4"}, "Show.S02E04.mkv"},
		{"title contains label", medianame.VideoTarget{MovieTitle: "The Trailer", MovieYear: "2024"}, []string{"The.Trailer.2024.1080p.mkv", "Sample.webm"}, "The.Trailer.2024.1080p.mkv"},
		{"invalid preview path", medianame.VideoTarget{}, []string{"Film.mp4", "../Sample.mkv"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			video := torrentVideo{target: tc.target}
			for i, file := range tc.files {
				if !video.consider(file, int64(10000-i), true) {
					if tc.want != "" {
						t.Fatal("unexpected ambiguity")
					}
					return
				}
			}
			got := video.result("/downloads")
			if got.Path != tc.want || tc.want == "" && got.Status != "ambiguous" || tc.want != "" && got.Status != "ready" {
				t.Fatal(got)
			}
		})
	}
	var video torrentVideo
	if !video.consider("Sample.mp4", 100, true) || video.consider("Film.mp4", 100, false) {
		t.Fatal("partial movie accepted")
	}
}

func TestEditionDiscsRequireWholeTransfer(t *testing.T) {
	const a, b = "Film.2024.Extended.CD1.webm", "Film.2024.Extended.CD2.webm"
	for _, tc := range []struct {
		files []string
		want  int
	}{
		{[]string{a, b}, 2}, {[]string{b, "Samples/trailer.mp4", a}, 2},
		{[]string{a}, 0}, {[]string{"Film.2024.Extended.Disc1.webm"}, 0},
		{[]string{a, b, "Film.2024.Theatrical.CD3.webm"}, 0},
		{[]string{"extra.webm", a, b}, 0},
	} {
		v := torrentVideo{target: medianame.VideoTarget{MovieTitle: "Film", MovieYear: "2024", MovieEdition: "extended"}}
		for _, name := range tc.files {
			if !v.consider(name, 4096, true) {
				t.Fatal(name)
			}
		}
		if got := v.result("/data"); got.Status != "ambiguous" || got.Path != "" || len(got.Videos) != tc.want {
			t.Fatal(tc.files, got)
		}
	}
}

func TestTorrentReviewCandidates(t *testing.T) {
	var v torrentVideo
	for i, name := range []string{"sample.mp4", "Feature.mkv", "Trailers/preview.mkv", "Feature.Extended.mkv"} {
		if !v.consider(name, int64(100+i), true) {
			t.Fatal(name)
		}
	}
	got := v.result("/data")
	if got.Status != "ambiguous" || got.Path != "" || len(got.Videos) != 2 || got.Videos[0].Path != "Feature.mkv" || got.Videos[1].Size != 103 {
		t.Fatal("unexpected review", got)
	}
	if v.consider("Feature.mkv", 101, true) || v.consider("skipped.mp4", 100, false) {
		t.Fatal("accepted duplicate or skipped video")
	}
	for n := 2; n < 50; n++ {
		if !v.consider(strconv.Itoa(n)+"-copy.mkv", 1, true) {
			t.Fatal(n)
		}
	}
	if v.consider("overflow.mkv", 1, true) {
		t.Fatal("truncated review")
	}
}
