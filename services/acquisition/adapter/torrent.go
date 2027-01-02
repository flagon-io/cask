package adapter

import (
	"bytes"
	"context"
	"crypto/sha1" // BitTorrent v1 info hash
	"encoding/hex"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Only the torrent source reader can construct a non-empty verified upload.
type Torrent struct {
	hash string
	data []byte
}
type TorrentSource interface {
	FetchTorrent(context.Context, Connection, string, string, int64) (Torrent, error)
}
type TorrentClient interface {
	SubmitTorrent(context.Context, Connection, Torrent, string) contract.MovieResult
}

func (s *indexerAdapter) FetchTorrent(ctx context.Context, c Connection, raw, hash string, size int64) (Torrent, error) {
	if s.protocol != "torrent" {
		return Torrent{}, errUpstream
	}
	data, err := s.fetchRelease(ctx, c, raw, "application/x-bittorrent, application/octet-stream")
	if err != nil {
		return Torrent{}, err
	}
	return verifyTorrentForSource(data, hash, size, c)
}

// Decode canonical bencode with bounded nesting and allocations. Keep the
// original info slice because re-encoding it can change the swarm identity.
type bdecoder struct {
	rest, info []byte
	count      int
}

func (d *bdecoder) value(depth int) any {
	d.count++
	if depth > 16 || d.count > 65536 || len(d.rest) == 0 {
		return nil
	}
	raw := d.rest
	d.rest = raw[1:]
	switch raw[0] {
	case 'i':
		end := bytes.IndexByte(d.rest, 'e')
		if end < 1 || end > 20 {
			return nil
		}
		token := string(d.rest[:end])
		n, err := strconv.ParseInt(token, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != token {
			return nil
		}
		d.rest = d.rest[end+1:]
		return n
	case 'l':
		var list []any
		for len(d.rest) > 0 && d.rest[0] != 'e' {
			v := d.value(depth + 1)
			if v == nil {
				return nil
			}
			list = append(list, v)
		}
		if len(d.rest) == 0 {
			return nil
		}
		d.rest = d.rest[1:]
		return list
	case 'd':
		dict := map[string]any{}
		prev := ""
		for len(d.rest) > 0 && d.rest[0] != 'e' {
			k, ok := d.value(depth + 1).(string)
			if !ok || k <= prev {
				return nil
			}
			prev = k
			start := d.rest
			v := d.value(depth + 1)
			if v == nil {
				return nil
			}
			if depth == 0 && k == "info" {
				d.info = start[:len(start)-len(d.rest)]
			}
			dict[k] = v
		}
		if len(d.rest) == 0 {
			return nil
		}
		d.rest = d.rest[1:]
		return dict
	default:
		if raw[0] < '0' || raw[0] > '9' {
			return nil
		}
		end := bytes.IndexByte(raw, ':')
		if end < 1 || end > 8 {
			return nil
		}
		token := string(raw[:end])
		n, err := strconv.Atoi(token)
		if err != nil || strconv.Itoa(n) != token || n > len(raw)-end-1 {
			return nil
		}
		d.rest = raw[end+1+n:]
		return string(raw[end+1 : end+1+n])
	}
}

func torrentPart(v any) bool {
	s, ok := v.(string)
	return ok && s != "" && len(s) <= 255 && s != "." && s != ".." && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "/\\:") && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validFiles(info map[string]any, size int64) bool {
	if n, ok := info["length"]; ok {
		return n == size && info["files"] == nil
	}
	files, ok := info["files"].([]any)
	if !ok || len(files) == 0 {
		return false
	}
	seen := map[string]bool{}
	directories := map[string]bool{}
	for _, item := range files {
		f, _ := item.(map[string]any)
		n, ok := f["length"].(int64)
		parts, _ := f["path"].([]any)
		if len(f) != 2 || !ok || n < 0 || n > size || len(parts) == 0 {
			return false
		}
		size -= n
		var name strings.Builder
		for i, part := range parts {
			if !torrentPart(part) {
				return false
			}
			name.WriteByte('/')
			name.WriteString(strings.ToLower(part.(string)))
			if name.Len() > 4096 || seen[name.String()] {
				return false
			}
			if i < len(parts)-1 {
				directories[name.String()] = true
			}
		}
		key := name.String()
		if directories[key] {
			return false
		}
		seen[key] = true
	}
	return size == 0
}

// Only the origin is configuration. Never persist or return announce paths,
// which often contain a tracker passkey. Cask never contacts this URL.
func ValidTrackerOrigin(raw string) bool {
	if len(raw) > 300 || strings.ContainsAny(raw, "?#@\\%") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || raw != "https://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return false
	}
	hostname := u.Hostname()
	if strings.HasPrefix(u.Host, "[") {
		addr, err := netip.ParseAddr(hostname)
		if err != nil || !addr.Is6() {
			return false
		}
	} else {
		if len(hostname) > 253 {
			return false
		}
		for _, label := range strings.Split(hostname, ".") {
			if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return false
			}
			for _, r := range label {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
					return false
				}
			}
		}
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return true
}

func trackerOrigin(raw string) string {
	if len(raw) > 4096 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	origin := "https://" + strings.ToLower(u.Host)
	if !trustedAnnounce(origin, raw) {
		return ""
	}
	return origin
}

func trustedAnnounce(origin, announce string) bool {
	if !ValidTrackerOrigin(origin) || len(announce) > 4096 || strings.ContainsAny(announce, "#\\") || strings.IndexFunc(announce, func(r rune) bool { return r <= 32 || r > 126 }) >= 0 {
		return false
	}
	u, err := url.Parse(announce)
	return err == nil && u.User == nil && u.Scheme == "https" &&
		strings.EqualFold("https://"+u.Host, origin) && strings.HasPrefix(announce, "https://"+u.Host+"/")
}

// Clients may ignore announce when announce-list is present. Keep the pinned
// primary reachable even if the source omitted it from the tiers. Bound the
// number of distinct endpoints a single torrent can ask the client to try.
func privateAnnounces(origin, primary string, raw any) string {
	encode := func(s string) string { return strconv.Itoa(len(s)) + ":" + s }
	out := "8:announce" + encode(primary)
	tiers, _ := raw.([]any)
	seen := map[string]bool{primary: false}
	var list strings.Builder
	for _, tier := range tiers {
		urls, _ := tier.([]any)
		var group strings.Builder
		for _, v := range urls {
			u, ok := v.(string)
			if !ok || seen[u] || (len(seen) >= 16 && u != primary) || !trustedAnnounce(origin, u) {
				continue
			}
			seen[u] = true
			group.WriteString(encode(u))
		}
		if group.Len() > 0 {
			list.WriteString("l" + group.String() + "e")
		}
	}
	if len(seen) == 1 {
		return out
	}
	out += "13:announce-listl"
	if !seen[primary] {
		out += "l" + encode(primary) + "e"
	}
	return out + list.String() + "e"
}

func verifyTorrentForSource(data []byte, hash string, size int64, c Connection) (Torrent, error) {
	if hash == "" {
		return Torrent{}, errUpstream
	}
	return checkTorrent(data, hash, size, c, "")
}

// ResolveRSSHash reads metainfo only for an eligible RSS or Torznab listing that already
// matches the search. Dispatch must independently verify the pinned hash.
func (s *indexerAdapter) ResolveRSSHash(ctx context.Context, c Connection, r Release) (string, error) {
	allowed := s.definition.ID == TorrentRSS && (c.PrivateTrackerOrigin == "" || c.InspectPrivateEnclosures) ||
		s.definition.ID == "torznab" && c.InspectPrivateEnclosures
	if !allowed || r.InfoHash != "" || r.Title == "" || r.SizeBytes == nil {
		return "", errUpstream
	}
	data, err := s.fetchRelease(ctx, c, r.TorrentURL, "application/x-bittorrent, application/octet-stream")
	if err != nil {
		return "", err
	}
	file, err := checkTorrent(data, "", *r.SizeBytes, c, r.Title)
	return file.hash, err
}

func checkTorrent(data []byte, hash string, size int64, c Connection, title string) (Torrent, error) {
	d := bdecoder{rest: data}
	root, _ := d.value(0).(map[string]any)
	info, _ := root["info"].(map[string]any)
	sum := sha1.Sum(d.info)
	if title != "" {
		name, _ := info["name"].(string)
		if _, single := info["length"]; single {
			for _, ext := range []string{".mkv", ".mp4", ".webm", ".avi", ".m4v", ".mov"} {
				if strings.HasSuffix(strings.ToLower(name), ext) {
					name = name[:len(name)-len(ext)]
					break
				}
			}
		}
		if !strings.EqualFold(title, name) {
			return Torrent{}, errUpstream
		}
		hash = hex.EncodeToString(sum[:])
	}
	if len(d.rest) != 0 || size <= 0 || hex.EncodeToString(sum[:]) != hash || !torrentPart(info["name"]) {
		return Torrent{}, errUpstream
	}
	// Only pinned tracker URLs survive outside the original info dictionary.
	private := c.PrivateTrackerOrigin != ""
	prefix := "d"
	if private {
		announce, _ := root["announce"].(string)
		if info["private"] != int64(1) || !trustedAnnounce(c.PrivateTrackerOrigin, announce) {
			return Torrent{}, errUpstream
		}
		prefix += privateAnnounces(c.PrivateTrackerOrigin, announce, root["announce-list"])
	}
	for k, v := range info {
		switch k {
		case "name", "length", "files", "piece length", "pieces":
		case "source":
			if !private || !torrentPart(v) {
				return Torrent{}, errUpstream
			}
		case "private":
			if !private && v != int64(0) {
				return Torrent{}, errUpstream
			}
		default:
			return Torrent{}, errUpstream
		}
	}
	length, _ := info["piece length"].(int64)
	pieces, _ := info["pieces"].(string)
	if length <= 0 || length > 64<<20 || len(pieces)%20 != 0 || int64(len(pieces)/20) != 1+(size-1)/length || !validFiles(info, size) {
		return Torrent{}, errUpstream
	}
	clean := append([]byte(prefix+"4:info"), d.info...)
	if c.RSSCookie != "" && containsRSSCookie(c.RSSCookie, string(clean)) {
		return Torrent{}, errUpstream
	}
	return Torrent{hash, append(clean, 'e')}, nil
}
