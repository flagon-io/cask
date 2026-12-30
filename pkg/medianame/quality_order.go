package medianame

import (
	"slices"
	"strings"
)

// QualityKey maps the v3 Sonarr and Radarr names to the same allowlist.
func QualityKey(name string) (string, string) {
	switch name {
	case "Bluray-1080p Remux":
		name = "Remux-1080p"
	case "Bluray-2160p Remux":
		name = "Remux-2160p"
	}
	source, res, _ := strings.Cut(name, "-")
	if res != "720p" && res != "1080p" && res != "2160p" {
		return "", ""
	}
	switch source {
	case "HDTV", "WEBDL", "WEBRip", "Bluray":
		return name, res
	case "Remux":
		if res != "720p" {
			return name, res
		}
	}
	return "", ""
}

// QualityOrder validates best-first tiers, deriving the legacy resolution
// list from first occurrences. A key can belong to exactly one tier.
func QualityOrder(tiers []string) (order [3]string, ok bool) {
	if len(tiers) == 0 || len(tiers) > 14 {
		return order, false
	}
	seen := map[string]bool{}
	n := 0
	for _, tier := range tiers {
		if len(tier) > 200 {
			return order, false
		}
		for name := range strings.SplitSeq(tier, ",") {
			key, res := QualityKey(name)
			if key == "" || key != name || seen[key] {
				return order, false
			}
			seen[key] = true
			if !slices.Contains(order[:], res) {
				order[n] = res
				n++
			}
		}
	}
	return order, true
}
