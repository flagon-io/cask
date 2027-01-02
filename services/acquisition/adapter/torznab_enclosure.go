package adapter

import (
	"net/url"
	"strings"
)

// Torznab may omit a hash and offer a typed file enclosure or the standard
// get operation instead. Never reinterpret a conflicting identity, a magnet,
// a details link or a foreign URL as permission to inspect another file.
func torznabEnclosure(c Connection, r xmlRelease, size int64) string {
	if !c.InspectPrivateEnclosures || size <= 0 || r.RSSHash != "" || r.RSSMagnet != "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Link)), "magnet:") {
		return ""
	}
	consistent := func(raw string) bool {
		n := positiveSize(raw)
		return n != nil && *n == size
	}
	if r.Size != "" && !consistent(r.Size) || r.RSSLength != "" && !consistent(r.RSSLength) {
		return ""
	}
	for _, a := range r.Attrs {
		switch strings.ToLower(strings.TrimSpace(a.Name)) {
		case "infohash", "magneturl":
			return ""
		case "size":
			if !consistent(a.Value) {
				return ""
			}
		}
	}
	raw := r.Enclosure.URL
	if raw == "" {
		raw = r.Link
	}
	target := downloadURL(c, raw)
	if target == "" {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil {
		return ""
	}
	if standardGet(c, u) != nil {
		return target
	}
	if r.Enclosure.URL == "" {
		return ""
	}
	kind, _, _ := strings.Cut(r.Enclosure.Type, ";")
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "application/x-bittorrent":
		return target
	case "", "application/octet-stream":
		if strings.HasSuffix(strings.ToLower(u.Path), ".torrent") {
			return target
		}
	}
	return ""
}
