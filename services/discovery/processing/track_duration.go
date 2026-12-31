package processing

import (
	"bufio"
	"context"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type packetSpan struct {
	start, end float64
	seen       bool
}

// Measure the selected video and each audio track independently. The
// longest track can mask a truncated sibling in FFmpeg's overall progress.
// Only retain two timestamps per stream, never packet contents or tags.
func readSpans(r io.Reader, streams []probeStream) ([]float64, bool) {
	spans := make(map[int]*packetSpan)
	var video *packetSpan
	var audio []*packetSpan
	for _, s := range streams {
		span := new(packetSpan)
		switch {
		case s.playable() && video == nil:
			video = span
		case s.Type == "audio":
			audio = append(audio, span)
		default:
			continue
		}
		if s.Index < 0 || spans[s.Index] != nil {
			return nil, false
		}
		spans[s.Index] = span
	}
	if video == nil {
		return nil, false
	}
	scan := bufio.NewScanner(r)
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			continue
		}
		id, rest, ok := strings.Cut(line, "|")
		n, err := strconv.Atoi(id)
		if err != nil || !ok {
			return nil, false
		}
		span := spans[n]
		if span == nil {
			continue
		}
		stamp, rest, ok := strings.Cut(rest, "|")
		pts, err := strconv.ParseFloat(stamp, 64)
		if !ok || err != nil || math.IsNaN(pts) || math.IsInf(pts, 0) {
			return nil, false
		}
		duration, _, _ := strings.Cut(rest, "|")
		end := pts + positiveNumber(duration)
		if !span.seen || pts < span.start {
			span.start = pts
		}
		if !span.seen || end > span.end {
			span.end = end
		}
		span.seen = true
	}
	var lengths []float64
	for _, s := range append(audio, video) {
		if !s.seen {
			return nil, false
		}
		lengths = append(lengths, s.end-s.start)
	}
	return lengths, scan.Err() == nil
}

func trackLengths(ctx context.Context, file *os.File, streams []probeStream) ([]float64, bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", videoFormats,
		"-show_entries", "packet=stream_index,pts_time,duration_time:packet_side_data=", "-of", "compact=p=0:nk=1", "/proc/self/fd/3")
	cmd.Env = []string{"LANG=C"}
	cmd.ExtraFiles = []*os.File{file}
	var diagnostics decodeDiagnostics
	cmd.Stderr = &diagnostics
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil, false
	}
	lengths, ok := readSpans(out, streams)
	if !ok {
		cancel()
	}
	return lengths, cmd.Wait() == nil && ok && !bool(diagnostics)
}

func tracksComplete(ctx context.Context, original, staged *os.File, source, output []probeStream) bool {
	before, ok := trackLengths(ctx, original, source)
	if !ok {
		return false
	}
	after, ok := trackLengths(ctx, staged, output)
	if !ok || len(before) != len(after) {
		return false
	}
	for i, duration := range before {
		if !coversDuration(duration, after[i]) {
			return false
		}
	}
	return true
}
