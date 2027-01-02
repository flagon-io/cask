package processing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var ErrBaseline = errors.New("could not verify installed video resolution")
var ErrQuality = errors.New("could not verify advertised video resolution")
var probeSlots = make(chan struct{}, 2)

var ErrAudioLanguage = errors.New("required audio languages could not be verified")
var ErrAudio = errors.New("replacement has no recognized audio track")
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$`)

type videoInfo struct {
	Quality       string
	Width, Height int
	VideoCodec    string
	Tracks        []contract.EmbeddedTrack
}

type LocalFile struct {
	LinkedSeries     bool
	DetectedTemplate string
	ReplacementStem  string
	File             Receipt
	videoInfo
}

// Inspect only an open descriptor. Limit container types, protocols, runtime,
// concurrency and bytes captured. Discard track titles after classification and never log probe output.
func probeStreams(ctx context.Context, f *os.File, formats string) (probeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return probeResult{}, ctx.Err()
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", formats, "-probesize", "5000000", "-analyzeduration", "5000000", "-show_entries", "format=duration:stream=index,codec_type,codec_name,width,height,channels,field_order:stream_tags=language,title,handler_name:stream_disposition=comment,attached_pic,timed_thumbnails,still_image,default,forced", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	var buf bytes.Buffer
	cmd.Stdout = &limitedOutput{file: &buf, remaining: 128 << 10}
	if err := cmd.Run(); err != nil {
		return probeResult{}, ErrQuality
	}
	return decodeStreams(buf.Bytes())
}

const videoFormats = "mov,mp4,m4a,3gp,3g2,mj2,matroska,webm"

func probeVideo(ctx context.Context, f *os.File) (videoInfo, error) {
	streams, err := probeStreams(ctx, f, videoFormats)
	if err != nil {
		return videoInfo{}, err
	}
	return classifyVideo(streams.Streams)
}

// Track titles are untrusted metadata. Retain only a classification, never
// the free text, including when a conversion needs to preserve the marker.
type streamTags struct {
	Language   string
	commentary bool
}

func (t *streamTags) UnmarshalJSON(data []byte) error {
	var raw struct {
		Language, Title string
		Handler         string `json:"handler_name"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.Language = raw.Language
	t.commentary = medianame.Commentary(raw.Title, raw.Handler)
	return nil
}

type probeStream struct {
	Index                   int    `json:"index"`
	Type                    string `json:"codec_type"`
	Codec                   string `json:"codec_name"`
	FieldOrder              string `json:"field_order"`
	Width, Height, Channels int
	Tags                    streamTags
	Disposition             struct {
		Cover                    int `json:"attached_pic"`
		Thumbnails               int `json:"timed_thumbnails"`
		Still                    int `json:"still_image"`
		Default, Forced, Comment int
	}
}

func (s probeStream) commentary() bool {
	return s.Type == "audio" && (s.Disposition.Comment != 0 || s.Tags.commentary)
}

func (s probeStream) playable() bool {
	d := s.Disposition
	return s.Type == "video" && d.Cover == 0 && d.Thumbnails == 0 && d.Still == 0
}

type probeResult struct {
	Streams []probeStream
	Format  struct{ Duration string }
}

func decodeStreams(data []byte) (probeResult, error) {
	var result probeResult
	if json.Unmarshal(data, &result) != nil || len(result.Streams) > 128 {
		return probeResult{}, ErrQuality
	}
	return result, nil
}

func parseVideo(data []byte) (videoInfo, error) {
	streams, err := decodeStreams(data)
	if err != nil {
		return videoInfo{}, err
	}
	return classifyVideo(streams.Streams)
}

func classifyVideo(streams []probeStream) (videoInfo, error) {
	var out videoInfo
	video := false
	for _, stream := range streams {
		d := stream.Disposition
		switch stream.Type {
		case "video":
			if !stream.playable() {
				continue
			}
			if video {
				return videoInfo{}, ErrQuality
			}
			if (stream.Height == 480 || stream.Height == 576) && stream.Width < 1280 && stream.FieldOrder != "" && stream.FieldOrder != "unknown" && stream.FieldOrder != "progressive" {
				return videoInfo{}, ErrQuality
			}
			video = true
			out.VideoCodec, out.Width, out.Height = stream.Codec, stream.Width, stream.Height
		case "audio", "subtitle":
			language := strings.ToLower(stream.Tags.Language)
			if language == "und" || !languageTag.MatchString(language) {
				language = ""
			}
			out.Tracks = append(out.Tracks, contract.EmbeddedTrack{
				Kind: stream.Type, Commentary: stream.commentary(), Codec: stream.Codec, Language: language, Channels: stream.Channels, Default: d.Default != 0, Forced: d.Forced != 0,
			})
		}
	}
	w, h := out.Width, out.Height
	switch {
	case h == 480 && (w == 640 || w == 704 || w == 720 || w == 848 || w == 852 || w == 854):
		out.Quality = "480p"
	case h == 576 && (w == 704 || w == 720 || w == 768 || w == 1024):
		out.Quality = "576p"
	case w == 1280 && h >= 480 && h <= 720:
		out.Quality = "720p"
	case w == 1920 && h >= 720 && h <= 1080:
		out.Quality = "1080p"
	case w == 3840 && h >= 1440 && h <= 2160:
		out.Quality = "2160p"
	default:
		return videoInfo{}, ErrQuality
	}
	return out, nil
}

// Inspect the recorded file only. Verify both the open descriptor and
// the library entry so a concurrent replacement cannot report stale tracks.
func (p Receipt) InspectStreams(ctx context.Context, library string) (LocalFile, error) {
	if p.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return LocalFile{}, ErrChanged
	}
	defer root.Close()
	f, err := root.Open(p.Path)
	if err != nil {
		return LocalFile{}, ErrChanged
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !p.matchesOpen(f, stat) {
		return LocalFile{}, ErrChanged
	}
	info, err := probeVideo(ctx, f)
	if err != nil {
		return LocalFile{}, err
	}
	if p.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	return LocalFile{File: p, videoInfo: info}, nil
}

func (v videoInfo) RecognizedAudio() bool {
	for _, t := range v.Tracks {
		if t.Kind == "audio" && !t.Commentary && t.Codec != "" && t.Codec != "unknown" && t.Channels > 0 {
			return true
		}
	}
	return false
}

// Older monitors can have a baseline inferred from release labels. Verify
// the pinned library file before relying on that quality for a replacement.
func checkReplacement(ctx context.Context, root *os.Root, previous Receipt, quality string, next videoInfo) error {
	if !previous.matches(root, previous.Path) {
		return ErrChanged
	}
	f, err := root.Open(previous.Path)
	if err != nil {
		return ErrChanged
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !previous.matchesOpen(f, stat) {
		return ErrChanged
	}
	original, err := probeVideo(ctx, f)
	if err != nil || quality != "" && original.Quality != quality {
		return ErrBaseline
	}
	if next.RecognizedAudio() {
		return nil
	}
	for _, t := range original.Tracks {
		if t.Kind == "audio" {
			return ErrAudio
		}
	}
	return nil
}

// A loose movie shares its parent with unrelated films. Probe only the
// requested stem. Catalog separately verifies the unique reviewed identity.
func looseEntry(dst *os.Root, dir, stem string) (os.DirEntry, error) {
	var entry os.DirEntry
	for _, ext := range []string{".mkv", ".mp4", ".webm", ".m4v", ".avi", ".ts", ".mov", ".m2ts"} {
		info, err := dst.Lstat(filepath.Join(dir, stem+ext))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || entry != nil {
			return nil, ErrSource
		}
		entry = fs.FileInfoToDirEntry(info)
	}
	return entry, nil
}

// A linked title requires the tagged directory to be absent. Discovery
// verifies the catalog link separately.
func Inspect(ctx context.Context, library string, m Movie) (LocalFile, error) {
	var out LocalFile
	dir, stem, err := m.destination()
	if err != nil || m.TMDBID < 1 {
		return out, ErrSource
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return out, ErrSource
	}
	defer dst.Close()
	loose := false
	if m.LinkedMovie {
		tagged := m
		tagged.LinkedMovie = false
		standard, _, err := tagged.destination()
		if err != nil {
			return out, ErrSource
		}
		if _, err := dst.Lstat(standard); !os.IsNotExist(err) {
			return out, ErrSource
		}
		if _, err := dst.Lstat(dir); os.IsNotExist(err) {
			dir = filepath.Dir(dir)
			loose = true
		}
		for _, component := range []string{filepath.Dir(dir), dir} {
			if info, err := dst.Lstat(component); err != nil || !info.IsDir() {
				return out, ErrSource
			}
		}
	}
	if m.LinkedSeries {
		if m.Episode == 0 {
			return out, ErrSource
		}
		tagged := m
		tagged.LinkedSeries = false
		standard, _, err := tagged.destination()
		if err != nil {
			return out, ErrSource
		}
		if _, err := dst.Lstat(filepath.Dir(standard)); !os.IsNotExist(err) {
			return out, ErrSource
		}
		out.LinkedSeries = true
	}
	var entries []os.DirEntry
	if loose {
		entry, e := looseEntry(dst, dir, stem)
		if e != nil || entry == nil {
			return out, ErrSource
		}
		entries = []os.DirEntry{entry}
	} else {
		folder, openErr := dst.Open(dir)
		if openErr != nil {
			return out, ErrSource
		}
		defer folder.Close()
		entries, err = folder.ReadDir(10001)
	}
	if err != nil || len(entries) > 10000 {
		return out, ErrSource
	}
	var taggedQuality string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".mp4", ".mkv", ".webm", ".m4v", ".avi", ".ts", ".mov", ".m2ts":
		default:
			continue
		}
		if m.MovieEdition != "" {
			if other := medianame.LibraryEdition(name); other != "" && other != m.MovieEdition {
				continue
			}
		}
		if m.Episode > 0 {
			season, ep, _, exact := medianame.Episode(name)
			if exact && (season != m.Season || ep < m.Episode || ep > max(m.Episode, m.EpisodeEnd)) {
				continue
			}
			if span, ok := medianame.Combined(name); ok && (span.Season != m.Season || span.Last < m.Episode || span.First > max(m.Episode, m.EpisodeEnd)) {
				continue
			}
		}
		ext := filepath.Ext(name)
		if out.File.Path != "" || (ext != ".mkv" && ext != ".mp4" && ext != ".m4v" && ext != ".webm") {
			return LocalFile{}, ErrSource
		}
		if name != stem+ext || (m.LinkedSeries || m.LinkedMovie) && m.FilenameTemplate == "" {
			base := strings.TrimSuffix(name, ext)
			pattern, ok := m.inferTemplate(base)
			if !ok && !loose && m.FilenameTemplate == "" {
				out.ReplacementStem, taggedQuality = medianame.ReleaseStem(base)
				pattern, ok = m.inferTemplate(out.ReplacementStem)
			}
			if !ok {
				return LocalFile{}, ErrSource
			}
			out.DetectedTemplate = pattern
		}
		path := filepath.Join(dir, name)
		info, err := dst.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1 {
			return LocalFile{}, ErrSource
		}
		out.File = receipt(path, info)
	}
	if out.File.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	f, err := dst.Open(out.File.Path)
	if err != nil {
		return LocalFile{}, ErrSource
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || out.File != receipt(out.File.Path, info) {
		return LocalFile{}, ErrChanged
	}
	out.File.Sample, err = sampleFile(f, info.Size())
	if err != nil {
		return LocalFile{}, ErrSource
	}
	out.videoInfo, err = probeVideo(ctx, f)
	if err != nil {
		return LocalFile{}, err
	}
	if taggedQuality != "" && taggedQuality != out.Quality {
		return LocalFile{}, ErrBaseline
	}
	if out.File.Health(library) != "verified" {
		return LocalFile{}, ErrChanged
	}
	return out, nil
}

func (p Receipt) VersionID() string {
	name := filepath.Base(p.Path)
	id := strings.TrimSuffix(strings.TrimPrefix(name, ".cask-"), ".previous")
	if !ident.ValidV7(id) || name != ".cask-"+id+".previous" {
		return ""
	}
	return id
}

// Swapped identifies a completed exchange even after interruption between
// renameat2 and committing the new monitor state. Never toggle on replay.
func Swapped(library string, current, backup Receipt) bool {
	current.Path, backup.Path = backup.Path, current.Path
	return current.Health(library) == "verified" && backup.Health(library) == "verified"
}

func SwapVersion(library string, current, backup Receipt) error {
	dir := filepath.Dir(current.Path)
	if dir != filepath.Dir(backup.Path) || backup.VersionID() == "" || strings.HasPrefix(filepath.Base(current.Path), ".") || current.Inode == backup.Inode || current.Device != backup.Device || current.Health(library) != "verified" || backup.Health(library) != "verified" {
		return ErrChanged
	}
	dst, err := os.OpenRoot(library)
	if err != nil {
		return ErrChanged
	}
	defer dst.Close()
	root, err := dst.OpenRoot(dir)
	if err != nil {
		return ErrChanged
	}
	defer root.Close()
	a, b := filepath.Base(current.Path), filepath.Base(backup.Path)
	if !current.matches(root, a) || !backup.matches(root, b) {
		return ErrChanged
	}
	if err := exchange(root, a, b); err != nil {
		return ErrExchange
	}
	if !current.matches(root, b) || !backup.matches(root, a) {
		if current.matches(root, b) || backup.matches(root, a) {
			_ = exchange(root, a, b)
		}
		return ErrChanged
	}
	return nil
}

// Match FFmpeg's 0:V:0 and 0:a? mapping without applying upgrade resolution
// tiers. A phone recording may rotate during conversion.
func validConversion(source, converted []probeStream, keepSubtitles bool) bool {
	var video *probeStream
	var audio []probeStream
	for i, t := range source {
		if video == nil && t.playable() {
			video = &source[i]
		}
		if t.Type == "audio" {
			audio = append(audio, t)
		}
	}
	if video == nil || video.Width <= 0 || video.Height <= 0 {
		return false
	}
	seen := false
	for _, t := range converted {
		switch t.Type {
		case "video":
			if seen || !t.playable() || t.Codec != "h264" {
				return false
			}
			if !(t.Width == video.Width && t.Height == video.Height || t.Width == video.Height && t.Height == video.Width) {
				return false
			}
			seen = true
		case "audio":
			if len(audio) == 0 || t.Codec != "aac" || t.Channels <= 0 || t.Channels != audio[0].Channels || t.commentary() != audio[0].commentary() {
				return false
			}
			audio = audio[1:]
		case "subtitle":
			if !keepSubtitles {
				return false
			}
		default:
			return false
		}
	}
	return seen && len(audio) == 0
}

// A selective job copies H.264 and AAC. Embedded subtitles are omitted by default.
// Report potential work separately from stream health and file integrity.
func (v videoInfo) CodecReview() contract.CodecReview {
	r := contract.CodecReview{VideoCodec: v.VideoCodec, EncodeVideo: v.VideoCodec != "" && v.VideoCodec != "unknown" && v.VideoCodec != "h264"}
	for _, t := range v.Tracks {
		switch t.Kind {
		case "audio":
			if t.Codec == "aac" {
				r.CopyAudio++
			} else {
				r.EncodeAudio++
			}
		case "subtitle":
			r.DropSubtitles++
		}
	}
	return r
}

func hasAudioLanguages(streams []probeStream, required string) bool {
	if required == "" {
		return true
	}
	if !medianame.ValidAudioLanguages(required) {
		return false
	}
	for raw := range strings.SplitSeq(required, ",") {
		want := medianame.TrackLanguage(strings.Trim(raw, " "))
		found := false
		for _, stream := range streams {
			if stream.Type != "audio" || stream.commentary() || stream.Codec == "" || stream.Codec == "unknown" || stream.Channels < 1 {
				continue
			}
			tag := medianame.TrackLanguage(stream.Tags.Language)
			if tag == want || strings.HasPrefix(tag, want+"-") {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
