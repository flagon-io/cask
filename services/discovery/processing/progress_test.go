package processing

import (
	"strings"
	"testing"
)

func TestPerTrackSpans(t *testing.T) {
	streams := []probeStream{{Index: 0, Type: "video"}, {Index: 1, Type: "subtitle"}, {Index: 2, Type: "audio"}, {Index: 3, Type: "audio"}}
	// Preserve source audio order even when the packets arrive in a
	// different order and use different timestamp origins.
	data := "3|3|1\n0|10|1\n0|0|1\n1|5|N/A\n2|-1|1\n2|3|1\n3|5|1|\n"
	got, ok := readSpans(strings.NewReader(data), streams)
	if !ok || len(got) != 3 || got[0] != 5 || got[1] != 3 || got[2] != 11 {
		t.Fatal(got, ok)
	}
	for _, bad := range []string{"", "0|0|1\n", data + "2|NaN|1", data + "2|Inf|1", data + "invalid", data + strings.Repeat("z", 100000)} {
		if _, ok := readSpans(strings.NewReader(bad), streams); ok {
			t.Fatal("accepted missing or malformed packet timing")
		}
	}
}

func TestLiveConversionSpace(t *testing.T) {
	var out strings.Builder
	free := uint64(4)
	limit := limitedOutput{file: &out, remaining: 200, available: func() uint64 { return free }}
	if _, err := limit.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	free = 1
	if _, err := limit.Write([]byte("56")); err != ErrSpace || !limit.noSpace || limit.full || out.String() != "1234" {
		t.Fatal("shrinking reserve ignored or misclassified", err)
	}
}

func TestDecodedDuration(t *testing.T) {
	for _, tc := range []struct {
		source, decoded float64
		ok              bool
	}{
		{0, 0, true}, {0, 120, true}, {0.4, 0, false},
		{1, 0.25, false}, {1, 0.96, true}, {12, 12.02, true},
		{7200, 7198, true}, {7200, 7197.9, false},
	} {
		if coversDuration(tc.source, tc.decoded) != tc.ok {
			t.Fatal(tc)
		}
	}
}

func TestFFmpegProgressChunks(t *testing.T) {
	var seen []Progress
	p := progressWriter{report: func(v Progress) { seen = append(seen, v) }}
	input := "out_time_us=1500000\nspeed= 2.0x\nprogress=continue\r\n" + strings.Repeat("x", 5000) + "out_time_us=999\nspeed=NaNx\nprogress=end\n"
	for i := range input {
		_, _ = p.Write([]byte{input[i]})
	}
	if len(seen) != 2 || seen[0].Seconds != 1.5 || seen[0].Speed != 2 || seen[1].Seconds != 1.5 || seen[1].Speed != 0 || seen[1].Duration != 0 {
		t.Fatal(seen)
	}
}
