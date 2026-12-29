package adapter

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

const TorrentRSS = "torrent_rss"
const maxRSSItems = 5000

// RSS has no search API. Send only the optional feed credential, and
// apply the search locally before slicing so unrelated entries cost no pages.
func (s *indexerAdapter) rssPage(ctx context.Context, c Connection, query string, limit, offset int) (SearchPage, error) {
	if limit <= 0 || offset < 0 || c.FlareSolverrURL != "" {
		return SearchPage{}, errUpstream
	}
	body, err := s.indexerGET(ctx, c, url.Values{})
	if err != nil {
		return SearchPage{}, err
	}
	var rss xmlRSS
	if parseXML(body, &rss) != nil || rss.Channel == nil || len(rss.Channel.Items) > maxRSSItems || rss.Channel.Response != nil {
		return SearchPage{}, errors.New("Expected a direct RSS feed with up to 5000 items")
	}
	entries := rss.Channel.Items
	valid := entries[:0]
	for _, row := range entries {
		if normalizeTorrentItem(c, &row) {
			valid = append(valid, row)
		}
	}
	if len(entries) > 0 && len(valid) == 0 {
		return SearchPage{}, errors.New("No supported RSS items with a v1 magnet or a verified torrent link")
	}
	rss.Channel.Items = valid
	page, err := s.releasePage(c, rss, maxRSSItems, 0)
	if err != nil {
		return SearchPage{}, err
	}
	search := medianame.Words(query)
	matches := page.Items[:0]
	for _, item := range page.Items {
		if query != "" && (search == "" || !strings.Contains(" "+medianame.Words(item.Title)+" ", " "+search+" ")) {
			continue
		}
		matches = append(matches, item)
	}
	start := min(offset, len(matches))
	end := start + min(limit, len(matches)-start)
	return SearchPage{Items: matches[start:end], NextOffset: end, More: end < len(matches)}, nil
}

// Prefer swarm identity. A public enclosure without a hash gets a feed
// checkpoint only. It cannot be selected until its metainfo is verified.
func normalizeTorrentItem(c Connection, r *xmlRelease) bool {
	r.Title = strings.TrimSpace(r.Title)
	if r.Title == "" {
		return false
	}
	var hash, magnet string
	accept := func(raw string) bool {
		h := MagnetHash(strings.TrimSpace(raw))
		if h == "" || hash != "" && h != hash {
			return false
		}
		hash = h
		return true
	}
	acceptHash := func(h string) bool { return (len(h) == 32 || len(h) == 40) && accept("magnet:?xt=urn:btih:"+h) }
	if h := strings.TrimSpace(r.RSSHash); h != "" && !acceptHash(h) {
		return false
	}
	r.Link = strings.TrimSpace(r.Link)
	r.Enclosure.URL = strings.TrimSpace(r.Enclosure.URL)
	for _, v := range []string{r.Link, r.Enclosure.URL, strings.TrimSpace(r.RSSMagnet)} {
		if strings.HasPrefix(v, "magnet:") {
			if !accept(v) {
				return false
			}
			magnet = v
		}
	}
	acceptSize := func(raw string) bool {
		raw = strings.TrimSpace(raw)
		n := positiveSize(raw)
		if n == nil {
			return false
		}
		if old := positiveSize(r.Size); old != nil && *old != *n {
			return false
		}
		r.Size = raw
		return true
	}
	for _, a := range r.Attrs {
		switch strings.ToLower(a.Name) {
		case "size":
			if !acceptSize(a.Value) {
				return false
			}
		case "infohash":
			if !acceptHash(a.Value) {
				return false
			}
		case "magneturl":
			if !accept(a.Value) {
				return false
			}
			magnet = a.Value
		}
	}
	if hash == "" {
		// Never interpret an ordinary link or malformed magnet as a file.
		u, err := url.Parse(downloadURL(c, r.Enclosure.URL))
		if err != nil || !strings.HasSuffix(strings.ToLower(u.Path), ".torrent") || (c.PrivateTrackerOrigin != "" && !c.InspectPrivateEnclosures) || strings.TrimSpace(r.RSSMagnet) != "" || strings.HasPrefix(r.Link, "magnet:") {
			return false
		}
	}
	if size := strings.TrimSpace(r.RSSLength); size != "" {
		if !acceptSize(size) {
			return false
		}
	}
	if magnet == "" || c.PrivateTrackerOrigin != "" {
		link := r.Enclosure.URL
		if link == "" || strings.HasPrefix(link, "magnet:") {
			link = r.Link
		}
		if positiveSize(r.Size) == nil || downloadURL(c, link) == "" {
			return false
		}
		// The length of a torrent enclosure can be the metainfo size.
		r.Enclosure.Length = ""
	}
	if hash == "" {
		identity := strings.TrimSpace(r.GUID)
		if identity == "" {
			identity = r.Enclosure.URL
		}
		r.GUID = OpaqueID("rss/enclosure", identity+"\x00"+r.Title+"\x00"+r.Size)
		r.Attrs = append(r.Attrs, xmlAttr{Name: "seeders", Value: r.RSSSeeds})
		return true
	}
	if magnet != "" {
		r.Attrs = append(r.Attrs, xmlAttr{Name: "magneturl", Value: "magnet:?xt=urn:btih:" + hash})
	}
	r.Attrs = append(r.Attrs, xmlAttr{Name: "infohash", Value: hash}, xmlAttr{Name: "seeders", Value: r.RSSSeeds})
	r.GUID = hash
	return true
}
