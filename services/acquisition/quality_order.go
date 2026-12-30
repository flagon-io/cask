package acquisition

import (
	"regexp"
	"strings"
)

var releaseSources = regexp.MustCompile(`\b(?:web(?: ?dl| ?rip)?|blu ?ray|bdrip|brip|brrip|remux|hdtv)\b`)

// sourceTier reads only the normalized suffix, after title and episode matching.
// A bare WEB label is safe only if both interpretations share a tier.
func sourceTier(suffix, quality string, tiers []string) int {
	source := ""
	for _, label := range releaseSources.FindAllString(suffix, -1) {
		next := map[string]string{"web": "WEB", "webdl": "WEBDL", "webrip": "WEBRip", "hdtv": "HDTV", "remux": "Remux"}[strings.ReplaceAll(label, " ", "")]
		if next == "" {
			next = "Bluray"
		}
		if source == "Remux" && next == "Bluray" {
			continue
		}
		if source != "" && source != next && !(source == "Bluray" && next == "Remux") {
			return 0
		}
		source = next
	}
	rank := func(name string) int {
		key := "," + name + "-" + quality + ","
		for i, tier := range tiers {
			if strings.Contains(","+tier+",", key) {
				return i + 1
			}
		}
		return 0
	}
	if source == "WEB" {
		if dl := rank("WEBDL"); dl == rank("WEBRip") {
			return dl
		}
		return 0
	}
	return rank(source)
}
