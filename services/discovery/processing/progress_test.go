package processing

import (
	"strings"
	"testing"
)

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
