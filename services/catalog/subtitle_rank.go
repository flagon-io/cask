package catalog

import (
	"cmp"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Compare normalized labels locally. Return only fixed explanations, never
// the filename, directory or unmatched words from the library.
var subtitleTags = []struct {
	pattern *regexp.Regexp
	label   string
	points  int
}{
	{regexp.MustCompile(`\b(directors cut|director s cut|extended|theatrical|unrated|final cut)\b`), "edition", 35},
	{regexp.MustCompile(`\b(webdl|webrip|bluray|bdrip|hdtv|dvdrip|remux)\b`), "source", 20},
	{regexp.MustCompile(`\b(480p|576p|720p|1080p|2160p)\b`), "resolution", 5},
}
var subtitleAliases = strings.NewReplacer("blu ray", "bluray", "web dl", "webdl", "web rip", "webrip", "director s cut", "directors cut")

func subtitleWords(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".webm", ".srt", ".vtt":
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return subtitleAliases.Replace(medianame.Words(name))
}

func scoreSubtitle(local, release string, c *contract.SubtitleCandidate) {
	remote := subtitleWords(release)
	if local != "" && local == remote {
		c.MatchScore = 100
		c.MatchReasons = []string{"Same release name"}
		return
	}
	for _, tag := range subtitleTags {
		a, b := tag.pattern.FindString(local), tag.pattern.FindString(remote)
		if a == "" || b == "" {
			continue
		}
		if a == b {
			c.MatchScore += tag.points
			c.MatchReasons = append(c.MatchReasons, "Same "+tag.label)
		} else {
			c.MatchScore -= tag.points
			c.MatchReasons = append(c.MatchReasons, "Different "+tag.label)
		}
	}
}

func rankSubtitles(items []contract.SubtitleCandidate) []contract.SubtitleCandidate {
	slices.SortStableFunc(items, func(a, b contract.SubtitleCandidate) int {
		if byScore := cmp.Compare(b.MatchScore, a.MatchScore); byScore != 0 {
			return byScore
		}
		return cmp.Compare(b.Downloads, a.Downloads)
	})
	return items[:min(10, len(items))]
}
