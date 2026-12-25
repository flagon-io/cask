package processing

import (
	"os/exec"
	"slices"
	"testing"
)

func TestEncoderPresets(t *testing.T) {
	for name, want := range map[string]string{"cpu": "libx264", "vaapi": "h264_vaapi", "nvenc": "h264_nvenc"} {
		device, args := conversionCodecs([]probeStream{{Type: "video", Codec: "hevc"}}, true, name)
		if !slices.Contains(args, want) || (len(device) > 0) != (name == "vaapi") {
			t.Fatal(name, device, args)
		}
		device, args = conversionCodecs([]probeStream{{Type: "video", Codec: "h264"}}, true, name)
		if len(device) != 0 || !slices.Equal(args, []string{"-c:v", "copy"}) {
			t.Fatal("remux needs no device", name)
		}
	}
	if TestEncoderAccess(t.Context(), "-arbitrary") {
		t.Fatal("invalid encoder")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if !TestEncoderAccess(t.Context(), "cpu") {
		t.Fatal("CPU test failed")
	}
}
