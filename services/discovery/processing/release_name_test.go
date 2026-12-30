package processing

import (
	"testing"

	"github.com/flagon-io/cask/pkg/medianame"
)

func TestReleaseStem(t *testing.T) {
	film := Movie{Title: "District 2024", Year: "2023", TMDBID: 42}
	series := film
	series.Season, series.Episode, series.EpisodeEnd = 2, 3, 4
	cut := film
	cut.MovieEdition = "extended"
	for _, tc := range []struct {
		movie               Movie
		name, want, quality string
	}{
		{film, "District 2024 (2023) [Bluray-1080p Proper][DTS 5.1][x264]-Group", "District 2024 (2023)", "1080p"},
		{film, "District 2024 (2023) [Bluray-2160p][DTS-HD MA 7.1][DoVi HDR10+][HEVC 10-bit]-Group", "District 2024 (2023)", "2160p"},
		{film, "District 2024 (2023).1080p.WEB-DL.DD+5.1.Dolby.Vision.H.265-Group", "District 2024 (2023)", "1080p"},
		{film, "District 2024 (2023) [720p]", "District 2024 (2023)", "720p"},
		{film, "District 2024 (2023) - 720p WEB-DL H.264", "District 2024 (2023)", "720p"},
		{cut, "District 2024 (2023) [WEBDL-720p] {edition-Extended}", "District 2024 (2023) {edition-Extended}", "720p"},
		{series, "District 2024 - S02E03-E04.720p.WEB-DL.x264-Group", "District 2024 - S02E03-E04", "720p"},
	} {
		stem, quality := medianame.ReleaseStem(tc.name)
		if _, ok := tc.movie.inferTemplate(stem); !ok || stem != tc.want || quality != tc.quality {
			t.Errorf("unexpected match for %q: %q %q", tc.name, stem, quality)
		}
	}
	for _, name := range []string{
		"District 2024 [720p]", "District 2024 (2021) [720p]", "District 2024 (2023) {tmdb-40} [720p]",
		"District 2024 (2023) [720p]-IMAX", "District 2024 (2023) [720p]-Uncut", "District 2024 (2023) [720p]-Commentary",
		"District 2024 (2023) [720p]-Extended", "District 2024 (2023) [720p]-Sample", "District 2024 (2023) [720p]-CD1",
		"District 2024 (2023) [720p]-S02E03", "District 2024 (2023) [720p][1080p]", "District 2024 (2023) [720p][commentary]",
		"District 2024 (2023) [720p] {edition-Extended}", "District 2024 (2023) [720p][x264]-../Other",
		"District 2024 - S02E03.720p", "District 2024 - S02E03-E05.720p", "District 2024 - S02E03-E04.720p-E05",
	} {
		stem, _ := medianame.ReleaseStem(name)
		for _, m := range []Movie{film, series} {
			if _, ok := m.inferTemplate(stem); ok {
				t.Errorf("unsafe match %q as %q", name, stem)
			}
		}
	}
}
