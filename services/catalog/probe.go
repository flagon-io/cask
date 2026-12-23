package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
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
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm", "-probesize", "5000000", "-analyzeduration", "5000000", "-show_entries", "stream=codec_type,codec_name:stream_disposition=attached_pic", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{file}
	data, err := cmd.Output()
	var result struct {
		Streams []struct {
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Disposition struct {
				Cover int `json:"attached_pic"`
			} `json:"disposition"`
		}
	}
	if err != nil || len(data) > 256<<10 || json.Unmarshal(data, &result) != nil {
		return out, errors.New("cannot inspect video")
	}
	for _, stream := range result.Streams {
		if stream.Type == "video" && stream.Disposition.Cover == 0 && out.Video == "" {
			out.Video = stream.Codec
		}
		if stream.Type == "audio" && out.Audio == "" {
			out.Audio = stream.Codec
		}
	}
	v.format = &out
	return out, nil
}
