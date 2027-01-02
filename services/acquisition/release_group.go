package acquisition

import (
	"regexp"
	"strings"
)

var (
	groupQuality    = regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(?:480|576|720|1080|2160)p(?:$|[^\pL\pN])`)
	groupDecoration = regexp.MustCompile(`(?i)(?:\.(?:torrent|nzb|mkv|mp4|m4v|avi|webm|ts|m2ts)|[ ._]*\[(?:[a-f0-9]{8}|ettv|eztv|rartv|rarbg|tgx|torrentgalaxy)\]|-(?:obfuscated|scrambled|postbot|nzbgeek))+$`)
	dottedGroup     = regexp.MustCompile(`(?i)^(?:\pL\.)+\pL$|^yts\.(?:mx|ag|lt)$`)
	groupName       = regexp.MustCompile(`^[\pL\pN]+(?:[._ -][\pL\pN]+)*$`)
	groupTechnical  = regexp.MustCompile(`(?i)^(?:[se]\d+|[a-f0-9]{8}|\d+|\d+bit|\d+[ip]|web|dl|rip|webdl|webrip|hdtv|bdrip|bluray|ray|remux|dts|ma|hd|x|es|bit|hdr(?:10)?|dv|sdr|uhd|atmos|truehd|aac|ddp?|[hx]26[45]|hevc|av1|vp9|eng?|ger|fre|fra|ita|spa|cat|jap|multi|dubbed|proper|repack|sample|complete|redacted)$`)
)

func usableGroup(s string) bool {
	if len(s) > 64 || !groupName.MatchString(s) {
		return false
	}
	tokens := words(s)
	return !resolutions.MatchString(tokens) && !groupTechnical.MatchString(strings.ReplaceAll(tokens, " ", ""))
}

func leadingReleaseGroup(raw string) (string, string) {
	if rest, ok := strings.CutPrefix(strings.TrimSpace(raw), "["); ok {
		if group, after, ok := strings.Cut(rest, "]"); ok && usableGroup(group) {
			return group, after
		}
	}
	return "", raw
}

// Read punctuation before normalization. The caller has already checked the
// title and episode identity. Only absolute numbering accepts a leading tag.
func parseReleaseGroup(raw string, allowPrefix bool) string {
	raw = strings.TrimSpace(raw)
	if allowPrefix {
		if group, _ := leadingReleaseGroup(raw); group != "" {
			return group
		}
	}
	// A dash in the movie or episode name cannot establish the group.
	positions := groupQuality.FindAllStringIndex(raw, -1)
	if len(positions) == 0 {
		return ""
	}
	tail := groupDecoration.ReplaceAllString(raw[positions[len(positions)-1][0]:], "")
	if strings.HasSuffix(tail, "]") {
		if i := strings.LastIndexByte(tail, '['); i >= 0 {
			if group := tail[i+1 : len(tail)-1]; usableGroup(group) {
				return group
			}
		}
		return ""
	}
	// Retain two-part names, but do not swallow the end of WEB-DL,
	// Blu-ray, DTS-HD or another technical label into the group.
	i := strings.LastIndexByte(tail, '-')
	if i < 0 {
		return ""
	}
	group := strings.TrimSpace(tail[i+1:])
	if strings.Contains(group, " ") || strings.Contains(group, ".") && !dottedGroup.MatchString(group) || !usableGroup(group) {
		return ""
	}
	if j := strings.LastIndexByte(tail[:i], '-'); j >= 0 {
		part := tail[j+1 : i]
		if !strings.ContainsAny(part, " ._") && usableGroup(part) && usableGroup(tail[j+1:]) {
			return tail[j+1:]
		}
	}
	return group
}
