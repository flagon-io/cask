package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Probe only the selected, already-open file. Restrict demuxers and protocol
// access so a playlist or an external URL cannot be opened as a local film.
var probeSlots = make(chan struct{}, 2)

func (v *localVideo) probe(ctx context.Context, file *os.File) (contract.PlaybackFormat, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.format != nil {
		return *v.format, nil
	}
	var out contract.PlaybackFormat
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	switch v.track.Container {
	case "webm":
		out.MIME = "video/webm"
	case "mkv":
		out.MIME = "video/x-matroska"
	default:
		out.MIME = "video/mp4"
	}
	data, err := mediaOutput(ctx, file, 256<<10, "ffprobe", "-show_entries", "format=duration:stream=index,codec_type,codec_name:stream_tags=language:stream_disposition=attached_pic,forced,hearing_impaired", "-of", "json", "/proc/self/fd/3")
	var result struct {
		Format  struct{ Duration string }
		Streams []struct {
			Index       int
			Tags        struct{ Language string }
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Disposition struct {
				Forced int
				SDH    int `json:"hearing_impaired"`
				Cover  int `json:"attached_pic"`
			} `json:"disposition"`
		}
	}
	if err != nil || json.Unmarshal(data, &result) != nil {
		return out, errors.New("cannot inspect video")
	}
	v.embedded = make(map[string]int)
	for _, stream := range result.Streams {
		if stream.Type == "subtitle" && len(out.Subtitles) < 32 {
			d := stream.Disposition
			if sub, ok := embeddedTrack(v.track.ID, stream.Index, stream.Codec, stream.Tags.Language, d.Forced != 0, d.SDH != 0); ok {
				out.Subtitles = append(out.Subtitles, sub)
				v.embedded[sub.ID] = stream.Index
			}
		}
		if stream.Type == "video" && stream.Disposition.Cover == 0 && out.Video == "" {
			out.Video = stream.Codec
		}
		if stream.Type == "audio" && out.Audio == "" {
			out.Audio = stream.Codec
		}
	}
	if seconds, err := strconv.ParseFloat(result.Format.Duration, 64); err == nil && seconds > 0 && seconds <= 604800 && !math.IsNaN(seconds) {
		out.DurationSeconds = seconds
		if out.Video != "" && compatibilityEnabled() {
			out.SegmentSeconds = segmentSeconds
		}
	}
	v.format = &out
	return out, nil
}

var subtitleLanguage = regexp.MustCompile(`^[a-z]{2,3}(?:-[a-z0-9]{2,8}){0,2}$`)

func embeddedTrack(id string, index int, codec, language string, forced, sdh bool) (contract.PlaybackSubtitle, bool) {
	var t contract.PlaybackSubtitle
	switch codec {
	case "subrip", "ass", "ssa", "mov_text", "webvtt", "text":
	default:
		return t, false // bitmap subtitles require OCR
	}
	if index < 0 {
		return t, false
	}
	t.Embedded = true
	t.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00embedded:%d", id, index))))
	t.Format = codec
	t.Language = strings.ToLower(language)
	if !subtitleLanguage.MatchString(t.Language) {
		t.Language = "und"
	}
	switch {
	case forced:
		t.Variant = "forced"
	case sdh:
		t.Variant = "sdh"
	}
	return t, true
}

// Limit output while reading, even when a container advertises large tags or cues.
type mediaBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *mediaBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.data.Len() {
		return 0, errors.New("media output too large")
	}
	return b.data.Write(p)
}

func mediaOutput(ctx context.Context, file *os.File, limit int, tool string, args ...string) ([]byte, error) {
	flags := []string{"-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-probesize", "5000000", "-analyzeduration", "5000000"}
	cmd := exec.CommandContext(ctx, tool, append(flags, args...)...)
	cmd.ExtraFiles = []*os.File{file}
	out := mediaBuffer{limit: limit}
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.data.Bytes(), nil
}

// Only the server-side stream index for this file can reach FFmpeg. Decode
// on selection and discard styling through the same parser used for sidecars.
func embeddedVTT(ctx context.Context, f *os.File, index int) string {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return ""
	}
	data, err := mediaOutput(ctx, f, maxSubtitle, "ffmpeg", "-nostdin", "-i", "/proc/self/fd/3", "-map", "0:"+strconv.Itoa(index), "-map_metadata", "-1", "-c:s", "webvtt", "-f", "webvtt", "pipe:1")
	if err != nil {
		return ""
	}
	return subtitleVTT(string(data))
}
