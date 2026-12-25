package processing

import (
	"context"
	"os/exec"
	"time"
)

// Only fixed encoder presets reach FFmpeg. A selective remux needs no GPU.
func encoderArgs(encoder string) (device, video []string) {
	switch encoder {
	case "cpu", "":
		return nil, []string{"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-pix_fmt", "yuv420p", "-threads", "2"}
	case "nvenc":
		return nil, []string{"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-cq", "21", "-b:v", "0", "-pix_fmt", "yuv420p"}
	case "vaapi":
		return []string{"-vaapi_device", "/dev/dri/renderD128"}, []string{"-vf", "format=nv12,hwupload", "-c:v", "h264_vaapi", "-qp", "21"}
	default:
		return nil, nil
	}
}

// Listing encoders does not establish driver or device access. Encode a
// short synthetic sample with the same arguments used by the import worker.
func TestEncoderAccess(ctx context.Context, encoder string) bool {
	device, video := encoderArgs(encoder)
	if video == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	args := []string{"-nostdin", "-v", "error", "-xerror"}
	args = append(args, device...)
	args = append(args, "-f", "lavfi", "-i", "color=size=1280x720:rate=24:duration=0.5")
	args = append(args, video...)
	args = append(args, "-f", "null", "-")
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Env = []string{"LANG=C"}
	return cmd.Run() == nil
}
