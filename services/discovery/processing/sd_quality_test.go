package processing

import "testing"

func TestSDClassification(t *testing.T) {
	for _, tc := range []struct {
		w, h        int
		field, want string
	}{
		{640, 480, "progressive", "480p"}, {720, 480, "", "480p"}, {854, 480, "unknown", "480p"},
		{720, 576, "progressive", "576p"}, {768, 576, "", "576p"}, {1024, 576, "progressive", "576p"},
		{720, 576, "tt", ""}, {720, 480, "bb", ""}, {320, 480, "", ""}, {854, 470, "", ""},
		{1280, 480, "progressive", "720p"}, {1280, 576, "progressive", "720p"},
	} {
		video, err := classifyVideo([]probeStream{{Type: "video", Codec: "h264", Width: tc.w, Height: tc.h, FieldOrder: tc.field}})
		if video.Quality != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%dx%d %s: %q %v", tc.w, tc.h, tc.field, video.Quality, err)
		}
	}
}
