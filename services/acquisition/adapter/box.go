package adapter

import (
	"path"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// CoversBox reads only metainfo that passed the v1 hash, size, path and
// tracker checks. Even unselected episodes must be present exactly once.
// No title or path from the torrent is returned to the browser.
func (t Torrent) CoversBox(q contract.MovieSearch, listing string) bool {
	if len(q.BoxEpisodeCounts) < 2 || len(q.BoxEpisodeCounts) > 10 || t.hash == "" {
		return false
	}
	d := bdecoder{rest: t.data}
	root, _ := d.value(0).(map[string]any)
	info, _ := root["info"].(map[string]any)
	name, _ := info["name"].(string)
	files, _ := info["files"].([]any)
	if name == "" || medianame.Words(name) != medianame.Words(listing) || len(files) == 0 {
		return false
	}
	counts := map[int]int{}
	total := 0
	titles := map[string][2]int{}
	for i, n := range q.BoxEpisodeCounts {
		season := q.PackFirstSeason + i
		if len(q.PackSeasons) > 0 {
			if len(q.PackSeasons) != len(q.BoxEpisodeCounts) {
				return false
			}
			season = q.PackSeasons[i]
		}
		if n < 1 || n > 9999 || season < 1 || season > 999 || counts[season] != 0 {
			return false
		}
		counts[season] = n
		if len(q.BoxTitleKeys) > 0 {
			if total+n > len(q.BoxTitleKeys) {
				return false
			}
			for j, key := range q.BoxTitleKeys[total : total+n] {
				if key == "" {
					continue
				}
				if _, duplicate := titles[key]; duplicate {
					titles[key] = [2]int{}
					continue
				}
				titles[key] = [2]int{season, j + 1}
			}
		}
		total += n
	}
	if total > len(files) || len(q.BoxTitleKeys) > 0 && len(q.BoxTitleKeys) != total {
		return false
	}
	title := medianame.Words(q.Title)
	seen := map[[2]int]bool{}
	for _, item := range files {
		f := item.(map[string]any)
		parts := f["path"].([]any)
		base := parts[len(parts)-1].(string)
		switch strings.ToLower(path.Ext(base)) {
		case ".srt", ".vtt", ".ass", ".ssa", ".sub", ".idx", ".nfo", ".txt", ".jpg", ".jpeg", ".png", ".sfv":
			continue
		case ".mkv", ".mp4", ".m4v", ".webm":
		default:
			return false
		}
		season, ep, labelled, exact := medianame.Episode(base)
		if !labelled && len(parts) == 2 && len(titles) > 0 {
			label := medianame.BoxFileTitle(parts[0].(string) + "/" + base)
			coord := titles[label.Key]
			season, ep = coord[0], coord[1]
			exact = season > 0 && label.AllowsNumber(ep)
		}
		key := [2]int{season, ep}
		if !exact || ep < 1 || ep > counts[season] || seen[key] || f["length"].(int64) <= 0 {
			return false
		}
		if prefix := medianame.EpisodePrefix(medianame.AlignTitle(base, q.Title)); prefix != "" && prefix != title && prefix != title+" "+q.Year {
			return false
		}
		for _, p := range parts[:len(parts)-1] {
			if folder, ok := medianame.BoxSeason(p.(string)); ok {
				if folder != season {
					return false
				}
			}
		}
		var relative strings.Builder
		for _, p := range parts {
			relative.WriteByte('/')
			relative.WriteString(p.(string))
		}
		if medianame.AncillaryVideo(relative.String()) {
			return false
		}
		seen[key] = true
	}
	return len(seen) == total
}
