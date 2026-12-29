package medianame

import (
	"path"
	"strings"
)

// AncillaryVideo identifies explicit previews and extras. A torrent can include preview clips alongside the feature. Only discard
// explicit ancillary labels. Never pick the largest file or the first match.
func AncillaryVideo(name string) bool {
	dir, base := path.Split(name)
	for part := range strings.SplitSeq(dir, "/") {
		switch Words(part) {
		case "sample", "samples", "trailer", "trailers", "extras", "featurettes", "deleted scenes", "behind the scenes":
			return true
		}
	}
	stem := Words(strings.TrimSuffix(base, path.Ext(base)))
	for _, label := range []string{"sample", "trailer", "featurette", "deleted scenes", "behind the scenes"} {
		if stem == label || strings.HasSuffix(stem, " "+label) {
			return true
		}
	}
	return false
}
