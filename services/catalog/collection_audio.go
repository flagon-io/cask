package catalog

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

type audioReport struct {
	Streams []struct {
		Codec string `json:"codec_name"`
		Type  string `json:"codec_type"`
		Tags  map[string]string
	}
	Format struct {
		Tags     map[string]string
		Duration string
	}
	Chapters []struct {
		Start string `json:"start_time"`
		End   string `json:"end_time"`
		Tags  struct{ Title string }
	}
}

func audioTags(ctx context.Context, f *os.File, kind string) collectionTags {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return collectionTags{Pending: true}
	}
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,m4a,3gp,3g2,mj2,flac,mp3,aac,ogg,wav,aiff", "-probesize", "2000000", "-analyzeduration", "2000000", "-show_entries", "stream=codec_name,codec_type:stream_tags:format=duration:format_tags:chapter=start_time,end_time:chapter_tags=title", "-of", "json", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{f}
	buf := mediaBuffer{limit: 512 << 10}
	cmd.Stdout = &buf
	var report audioReport
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return collectionTags{Pending: true}
	}
	if cmd.Run() != nil || json.Unmarshal(buf.data.Bytes(), &report) != nil {
		return collectionTags{Unreadable: true}
	}
	return report.tags(kind)
}

// Only album-artist tags identify collaborations. Track artist credits
// (including guests) must never satisfy an album watch.
func albumArtists(raw string) string {
	if len(raw) > 1024 {
		return ""
	}
	ids := strings.Split(strings.NewReplacer(",", ";", "/", ";").Replace(raw), ";")
	if len(ids) > 16 {
		return ""
	}
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if !releaseUUID.MatchString(id) {
			return ""
		}
		ids[i] = strings.ToLower(id)
	}
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ";")
}

func (r audioReport) tags(kind string) collectionTags {
	var t collectionTags
	fields := map[string]string{}
	merge := func(tags map[string]string) {
		for k, v := range tags {
			key := strings.NewReplacer(" ", "", "_", "", "-", "").Replace(strings.ToLower(k))
			if kind == "music" && key == "musicbrainzalbumartistid" {
				ids := albumArtists(v)
				if len(ids) == 0 || t.AlbumArtistID != "" && t.AlbumArtistID != ids {
					t.Conflict = true
					continue
				}
				t.AlbumArtistID = ids
				continue
			}
			if text := tagText(v); text != "" && text != "und" {
				fields[key] = text
			}
		}
	}
	for _, stream := range r.Streams {
		if stream.Type != "audio" {
			continue
		}
		if t.Codec != "" {
			return collectionTags{Conflict: true}
		}
		t.Codec = tagText(stream.Codec)
		merge(stream.Tags)
	}
	if t.Codec == "" {
		return collectionTags{Unreadable: true}
	}
	merge(r.Format.Tags)
	first := func(keys ...string) string {
		for _, k := range keys {
			if fields[k] != "" {
				return fields[k]
			}
		}
		return ""
	}
	t.Title = fields["album"]
	t.Creator = first("albumartist", "artist")
	if kind == "music" {
		if id := first("musicbrainzalbumid", "musicbrainzreleaseid"); id != "" {
			if releaseUUID.MatchString(id) {
				t.ProviderID = "mbid:" + strings.ToLower(id)
			} else {
				t.Conflict = true
			}
		}
		if id := fields["musicbrainzreleasegroupid"]; id != "" {
			if releaseUUID.MatchString(id) {
				t.ReleaseGroup = strings.ToLower(id)
			} else {
				t.Conflict = true
			}
		}
	} else {
		t.Creator = first("author", "albumartist", "artist")
		t.Language = fields["language"]
		t.Narrator = first("narrator", "readby")
		t.Publisher = fields["publisher"]
		if id := fields["isbn"]; id != "" {
			t.isbn(id)
		}
		if len(r.Chapters) > 0 {
			duration, err := strconv.ParseFloat(r.Format.Duration, 64)
			if err != nil || !finiteTime(duration) || duration <= 0 || len(r.Chapters) > 10000 {
				t.Conflict = true
				return t
			}
			var prior float64
			for _, chapter := range r.Chapters {
				start, a := strconv.ParseFloat(chapter.Start, 64)
				end, b := strconv.ParseFloat(chapter.End, 64)
				if a != nil || b != nil || !finiteTime(start) || !finiteTime(end) || start < prior || end <= start || end > duration+0.05 {
					t.Conflict = true
					return t
				}
				prior = end
			}
			t.Chapters = len(r.Chapters)
			for i, c := range r.Chapters[:min(12, t.Chapters)] {
				title := tagText(c.Tags.Title)
				if title == "" {
					title = "Chapter " + strconv.Itoa(i+1)
				}
				t.ChapterTitles = append(t.ChapterTitles, title)
			}
		}
	}
	number := func(v string) int {
		if v == "" {
			return 0
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 10000 {
			t.Conflict = true
			return 0
		}
		return n
	}
	pair := func(value, total string) (int, int) {
		pos, of, _ := strings.Cut(value, "/")
		n, m := number(of), number(total)
		if n != 0 && m != 0 && n != m {
			t.Conflict = true
		}
		return number(pos), max(n, m)
	}
	t.Track, t.Tracks = pair(first("track", "tracknumber"), first("tracktotal", "totaltracks"))
	t.Disc, t.Discs = pair(first("disc", "discnumber"), first("disctotal", "totaldiscs"))
	return t
}
func finiteTime(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
