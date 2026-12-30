package medianame

import "testing"

func TestRARVolume(t *testing.T) {
	for _, tc := range []struct {
		first    string
		index    int
		expected string
	}{
		{"movie.part001.rar", 0, "movie.part001.rar"},
		{"film.2024.part1.rar", 10, "film.2024.part11.rar"},
		{"movie.PART001.RAR", 9, "movie.PART010.RAR"},
		{"folder/movie.rar", 1, "folder/movie.r00"},
		{"movie.RAR", 100, "movie.R99"},
		{"movie.rar", 101, "movie.s00"},
		{"movie.rar", 255, "movie.t54"},
		{"movie.rar", 256, "movie.t55"},
		{"movie.rar", 900, "movie.z99"},
		{"movie.RAR", 900, "movie.Z99"},
		{"movie.part001.rar", 900, "movie.part901.rar"},
		{"movie.rar", 901, ""},
		{"movie.part001.rar", 901, ""},
		{"movie.part02.rar", 1, ""},
		{"movie.r00", 1, ""},
		{"movie.zip", 1, ""},
	} {
		if got := RARVolume(tc.first, tc.index); got != tc.expected {
			t.Errorf("%s volume %d got %q, want %q", tc.first, tc.index, got, tc.expected)
		}
	}
}
