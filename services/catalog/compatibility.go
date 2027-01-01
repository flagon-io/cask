package catalog

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const segmentSeconds = 8

// Separate from subtitle/format probes. Even a stalled reader holds at most
// one bounded output buffer and no worker after encoding.
var conversionSlots = make(chan struct{}, 2)

func compatibilityEnabled() bool {
	value := strings.TrimSpace(os.Getenv("CASK_PLAYBACK_TRANSCODE"))
	return value == "" || strings.EqualFold(value, "true")
}

func serveSegment(w http.ResponseWriter, r *http.Request, file *os.File, format contract.PlaybackFormat) {
	if !compatibilityEnabled() || format.SegmentSeconds != segmentSeconds {
		w.WriteHeader(http.StatusUnsupportedMediaType)
		return
	}
	raw := r.URL.Query().Get("segment")
	index, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || float64(index*segmentSeconds) >= format.DurationSeconds || r.Header.Get("Range") != "" {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		return
	}
	data, err := encodeSegment(r.Context(), file, index*segmentSeconds)
	if err != nil || len(data) == 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func encodeSegment(ctx context.Context, file *os.File, start uint64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	select {
	case conversionSlots <- struct{}{}:
		defer func() { <-conversionSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// Each segment starts with a key frame and carries its own initialization
	// data so a seek does not need to encode or download earlier segments.
	return mediaOutput(ctx, file, 8<<20, "ffmpeg", segmentArguments("/proc/self/fd/3", start, segmentSeconds)...)
}

func segmentArguments(input string, start, seconds uint64) []string {
	return []string{"-nostdin", "-threads", "3",
		"-ss", strconv.FormatUint(start, 10), "-i", input, "-t", strconv.FormatUint(seconds, 10),
		"-map", "0:V:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1",
		"-filter_threads", "2", "-vf", "fps=24,scale=w='min(1280,iw)':h='min(720,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2:flags=bilinear",
		"-c:v", "libx264", "-threads", "2", "-preset", "veryfast", "-profile:v", "baseline", "-level", "3.1",
		"-pix_fmt", "yuv420p", "-crf", "22", "-maxrate", "3M", "-bufsize", "4M", "-g", "48",
		"-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k",
		"-movflags", "+frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", "pipe:1"}
}
