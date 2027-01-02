package medianame

import (
	"slices"
	"strings"
)

// ValidResolution restricts release profiles to explicit progressive labels.
func ValidResolution(q string) bool {
	switch q {
	case "480p", "576p", "720p", "1080p", "2160p":
		return true
	}
	return false
}

// QualityKey maps the v3 Sonarr and Radarr names to the same allowlist.
func QualityKey(name string) (string, string) {
	switch name {
	case "Bluray-1080p Remux":
		name = "Remux-1080p"
	case "Bluray-2160p Remux":
		name = "Remux-2160p"
	}
	source, res, _ := strings.Cut(name, "-")
	if !ValidResolution(res) {
		return "", ""
	}
	switch source {
	case "HDTV", "WEBDL", "WEBRip", "Bluray":
		return name, res
	case "Remux":
		if res == "1080p" || res == "2160p" {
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
				if n == len(order) {
					return order, false
				}
				order[n] = res
				n++
			}
		}
	}
	return order, true
}
