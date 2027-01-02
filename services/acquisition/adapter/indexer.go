package adapter

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

type xmlCategory struct {
	ID       string        `xml:"id,attr"`
	Name     string        `xml:"name,attr"`
	Children []xmlCategory `xml:"subcat"`
}
type xmlCapability struct {
	Available string `xml:"available,attr"`
}
type xmlCaps struct {
	XMLName xml.Name `xml:"caps"`
	Limits  struct {
		Max string `xml:"max,attr"`
	} `xml:"limits"`
	Searching struct {
		Search xmlCapability `xml:"search"`
		Movie  xmlCapability `xml:"movie-search"`
		TV     xmlCapability `xml:"tv-search"`
	} `xml:"searching"`
	Categories []xmlCategory `xml:"categories>category"`
}

func indexerURL(c Connection, params url.Values) *url.URL {
	u := endpoint(c)
	if c.Secret != "" {
		params.Set("apikey", c.Secret)
	}
	u.RawQuery = params.Encode()
	return u
}
func downloadURL(c Connection, raw string) string {
	base := endpoint(c)
	if raw == "" || len(raw) > 8192 || base == nil || strings.ContainsAny(raw, "\\\r\n") {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return ""
	}
	return u.String()
}

// Only attach the saved key to a standard get request reconstructed
// against the configured endpoint. Preserve signed links byte for byte.
// Search results and dispatch identities never contain the added key.
func releaseURL(c Connection, raw string) string {
	target := downloadURL(c, raw)
	if target == "" || c.Secret == "" {
		return target
	}
	u, err := url.Parse(target)
	if err != nil {
		return ""
	}
	if q := standardGet(c, u); q != nil {
		return indexerURL(c, q).String()
	}
	return target
}

func standardGet(c Connection, u *url.URL) url.Values {
	if u.EscapedPath() != endpoint(c).EscapedPath() {
		return nil
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 2 || len(q["t"]) != 1 || q.Get("t") != "get" || len(q["id"]) != 1 || strings.TrimSpace(q.Get("id")) == "" {
		return nil
	}
	return q
}

func (s *indexerAdapter) fetchRelease(ctx context.Context, c Connection, raw, accept string) ([]byte, error) {
	target := downloadURL(c, raw)
	if s.definition.ID != TorrentRSS {
		target = releaseURL(c, raw)
	}
	if target == "" {
		return nil, errUpstream
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errUpstream
	}
	req.Header.Set("Accept", accept)
	return s.readIndexer(c, req)
}

func (s *indexerAdapter) indexerGET(ctx context.Context, c Connection, params url.Values) ([]byte, error) {
	target := indexerURL(c, params)
	if c.FlareSolverrURL != "" {
		return s.readFeed(ctx, c.FlareSolverrURL, target)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errUpstream
	}
	req.Header.Set("Accept", "application/xml, text/xml, application/rss+xml")
	return s.readIndexer(c, req)
}

// Strict decoding and bounded response sizes keep malformed RSS from being
// mistaken for a successful empty search. External entities are not resolved.
func parseXML(data []byte, out any) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(out); err != nil {
		return errUpstream
	}
	for {
		t, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return errUpstream
		}
		if _, ok := t.(xml.Comment); ok {
			continue
		}
		if text, ok := t.(xml.CharData); !ok || strings.TrimSpace(string(text)) != "" {
			return errUpstream
		}
	}
}
func (s *indexerAdapter) Capabilities(ctx context.Context, c Connection) (contract.AcquisitionCapabilities, error) {
	if s.definition.ID == TorrentRSS {
		_, err := s.rssPage(ctx, c, "", 1, 0)
		return contract.AcquisitionCapabilities{Search: true, Categories: []contract.AcquisitionCategory{}}, err
	}
	b, err := s.indexerGET(ctx, c, url.Values{"t": {"caps"}, "o": {"xml"}})
	if err != nil {
		return contract.AcquisitionCapabilities{}, err
	}
	var caps xmlCaps
	if parseXML(b, &caps) != nil {
		return contract.AcquisitionCapabilities{}, errors.New("Indexer did not return valid capabilities")
	}
	out := contract.AcquisitionCapabilities{Search: caps.Searching.Search.Available == "yes", MovieSearch: caps.Searching.Movie.Available == "yes", TVSearch: caps.Searching.TV.Available == "yes", Categories: []contract.AcquisitionCategory{}}
	out.Mapping = mapCategories(caps.Categories)
	if n, err := strconv.Atoi(caps.Limits.Max); err == nil && n > 0 {
		out.MaxResults = min(n, 10000)
	}
	seen := map[int]bool{}
	appendCategory := func(cat xmlCategory) {
		id, err := strconv.Atoi(cat.ID)
		name := CleanTitle(c, cat.Name)
		if err == nil && id > 0 && id <= 9999999 && name != "" && !seen[id] && len(out.Categories) < 500 {
			out.Categories = append(out.Categories, contract.AcquisitionCategory{ID: id, Name: name})
			seen[id] = true
		}
	}
	for _, cat := range caps.Categories {
		appendCategory(cat)
		for _, child := range cat.Children {
			appendCategory(child)
		}
	}
	return out, nil
}

// A subcategory such as HD or Anime can narrow a search unexpectedly.
// Only use unambiguous top-level names and never guess from a substring.
func mapCategories(roots []xmlCategory) contract.CategoryMapping {
	var out contract.CategoryMapping
	counts := map[int]int{}
	movies, series := 0, 0
	for _, cat := range roots {
		// IDs are shared across both levels. A child collision makes the
		// parent unsafe to suggest even when its translated name is unique.
		for _, child := range cat.Children {
			if id, err := strconv.Atoi(child.ID); err == nil {
				counts[id]++
			}
		}
		id, err := strconv.Atoi(cat.ID)
		if err != nil || id < 1 || id > 9999999 {
			continue
		}
		counts[id]++
		switch strings.ToLower(strings.Join(strings.Fields(cat.Name), " ")) {
		case "movie", "movies", "film", "films", "filme", "filmes", "película", "peliculas", "películas", "pelicula",
			"filmy", "filmer", "elokuvat", "фильмы", "фільми", "ταινίες", "filmler", "映画", "电影", "電影", "영화":
			movies++
			out.Movie = id
		case "tv", "tv shows", "television", "tv series", "series", "séries", "séries tv", "séries télévisées", "télévision",
			"serien", "tv-serien", "fernsehen", "series de televisión", "televisión", "séries de tv", "televisão", "serie tv",
			"seriale", "tv-series", "tv-serier", "tv-sarjat", "сериалы", "серіали", "σειρές", "diziler", "テレビドラマ", "电视剧", "電視劇", "드라마":
			series++
			out.Series = id
		}
	}
	if movies != 1 || counts[out.Movie] != 1 || out.Movie == 5000 {
		out.Movie = 0
	}
	if series != 1 || counts[out.Series] != 1 || out.Series == 2000 {
		out.Series = 0
	}
	return out
}

type xmlAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}
type xmlRelease struct {
	RSSHash   string `xml:"infoHash"`
	RSSMagnet string `xml:"magnetURI"`
	RSSLength string `xml:"contentLength"`
	RSSSeeds  string `xml:"seeds"`
	Title     string `xml:"title"`
	Link      string `xml:"link"`
	GUID      string `xml:"guid"`
	Published string `xml:"pubDate"`
	Size      string `xml:"size"`
	Enclosure struct {
		URL    string `xml:"url,attr"`
		Type   string `xml:"type,attr"`
		Length string `xml:"length,attr"`
	} `xml:"enclosure"`
	Attrs      []xmlAttr `xml:"attr"`
	Categories []string  `xml:"category"`
}
type xmlRSS struct {
	XMLName xml.Name `xml:"rss"`
	Channel *struct {
		Items    []xmlRelease `xml:"item"`
		Response *struct {
			Total  string `xml:"total,attr"`
			Offset string `xml:"offset,attr"`
		} `xml:"response"`
	} `xml:"channel"`
}

func number(v string) *int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}
func positiveSize(v string) *int64 {
	n := number(v)
	if n == nil || *n == 0 {
		return nil
	}
	return n
}
func publishTime(v string) string {
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC3339Nano, "Mon, 2 Jan 2006 15:04:05 -0700"} {
		if t, err := time.Parse(layout, strings.TrimSpace(v)); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return ""
}
func (s *indexerAdapter) Recent(ctx context.Context, c Connection, category []int, limit, offset int) ([]Release, bool, error) {
	return s.Search(ctx, c, "", category, limit, offset)
}

func (s *indexerAdapter) Search(ctx context.Context, c Connection, q string, category []int, limit, offset int) ([]Release, bool, error) {
	page, err := s.Page(ctx, c, q, nil, category, limit, offset)
	return page.Items, page.More, err
}

func (s *indexerAdapter) SearchTV(ctx context.Context, c Connection, tv TVQuery, category []int, limit, offset int) ([]Release, bool, error) {
	page, err := s.Page(ctx, c, tv.Title, &tv, category, limit, offset)
	return page.Items, page.More, err
}

func (s *indexerAdapter) Page(ctx context.Context, c Connection, q string, tv *TVQuery, category []int, limit, offset int) (SearchPage, error) {
	if s.definition.ID == TorrentRSS {
		if tv != nil || len(category) > 0 {
			return SearchPage{}, errUpstream
		}
		return s.rssPage(ctx, c, q, limit, offset)
	}
	params := url.Values{"t": {"search"}}
	if tv != nil {
		q = tv.Title
		params.Set("t", "tvsearch")
		params.Set("season", strconv.Itoa(tv.Season))
		if tv.Episode > 0 {
			params.Set("ep", strconv.Itoa(tv.Episode))
		}
	}
	params.Set("o", "xml")
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))
	if q != "" {
		params.Set("q", q)
	}
	if len(category) > 0 {
		ids := make([]string, len(category))
		for i, id := range category {
			ids[i] = strconv.Itoa(id)
		}
		params.Set("cat", strings.Join(ids, ","))
	}
	b, err := s.indexerGET(ctx, c, params)
	if err != nil {
		return SearchPage{}, err
	}
	var rss xmlRSS
	if parseXML(b, &rss) != nil || rss.Channel == nil {
		return SearchPage{}, errors.New("Indexer rejected search or returned invalid RSS; check credentials and capabilities")
	}
	return s.releasePage(c, rss, limit, offset)
}

func (s *indexerAdapter) releasePage(c Connection, rss xmlRSS, limit, offset int) (SearchPage, error) {
	items := make([]Release, 0, min(limit, len(rss.Channel.Items)))
	seen := map[string]bool{}
	if resp := rss.Channel.Response; resp != nil && resp.Offset != "" {
		if n := number(resp.Offset); n == nil || *n != int64(offset) {
			return SearchPage{}, errors.New("Indexer returned an unexpected page offset")
		}
	}
	for _, r := range rss.Channel.Items[:min(limit, len(rss.Channel.Items))] {
		title := r.Title
		if title == "" {
			continue
		}
		var size *int64
		var seeders *int
		tmdbID := 0
		var hash string
		invalidHash := false
		magnet := r.Link
		if strings.HasPrefix(r.Enclosure.URL, "magnet:?") {
			magnet = r.Enclosure.URL
		}
		categories := []int{}
		cats := map[int]bool{}
		addCategory := func(v string) {
			n, err := strconv.Atoi(v)
			if err == nil && n > 0 && n <= 9999999 && !cats[n] && len(categories) < 32 {
				cats[n] = true
				categories = append(categories, n)
			}
		}
		size = positiveSize(r.Size)
		if size == nil {
			size = positiveSize(r.Enclosure.Length)
		}
		for _, a := range r.Attrs {
			switch strings.ToLower(a.Name) {
			case "tmdbid":
				id, err := strconv.Atoi(a.Value)
				if err != nil || id <= 0 || tmdbID != 0 && tmdbID != id {
					tmdbID = -1
				} else {
					tmdbID = id
				}
			case "infohash":
				h := MagnetHash("magnet:?xt=urn:btih:" + a.Value)
				if h == "" || (len(a.Value) != 32 && len(a.Value) != 40) || hash != "" && hash != h {
					invalidHash = true
				}
				hash = h
			case "magneturl":
				magnet = a.Value
			case "size":
				if v := positiveSize(a.Value); v != nil {
					size = v
				}
			case "seeders":
				if v := number(a.Value); v != nil && *v <= 2147483647 && s.protocol == "torrent" {
					n := int(*v)
					seeders = &n
				}
			case "category":
				addCategory(a.Value)
			}
		}
		for _, v := range r.Categories {
			addCategory(v)
		}
		identity := r.GUID
		if identity == "" {
			identity = r.Title + "\x00" + r.Published + "\x00" + r.Enclosure.Length
		}
		id := identity
		if seen[id] {
			continue
		}
		seen[id] = true
		var nzb, torrent string
		if s.protocol == "torrent" {
			if invalidHash || hash != "" && strings.HasPrefix(magnet, "magnet:") && MagnetHash(magnet) != hash {
				continue
			}
			// A bare magnet loses the private announce URL. Require a verified file
			// even when the indexer also advertises a magnet for the same release.
			if c.PrivateTrackerOrigin != "" {
				if hash == "" {
					hash = MagnetHash(magnet)
				}
				magnet = ""
			}
			if (hash != "" || s.definition.ID == TorrentRSS) && !strings.HasPrefix(magnet, "magnet:") {
				raw := r.Enclosure.URL
				if raw == "" || strings.HasPrefix(raw, "magnet:") {
					raw = r.Link
				}
				torrent = downloadURL(c, raw)
			} else if s.definition.ID == "torznab" && c.InspectPrivateEnclosures && hash == "" && size != nil && !strings.HasPrefix(magnet, "magnet:") {
				torrent = torznabEnclosure(c, r, *size)
			}
		}
		if s.protocol == "usenet" {
			raw := r.Enclosure.URL
			if raw == "" {
				raw = r.Link
			}
			nzb = downloadURL(c, raw)
			magnet = ""
		}
		items = append(items, Release{TorrentURL: torrent, InfoHash: hash, NZBURL: nzb, TMDBID: tmdbID, Identity: id, Magnet: magnet, Protocol: s.protocol, Title: title, SizeBytes: size, Seeders: seeders, PublishedAt: publishTime(r.Published), Categories: categories})
		if len(items) == limit {
			break
		}
	}
	truncated := len(rss.Channel.Items) >= limit
	if rss.Channel.Response != nil {
		if n := number(rss.Channel.Response.Total); n != nil {
			truncated = len(rss.Channel.Items) > limit || *n > int64(offset+len(rss.Channel.Items))
		}
	}
	return SearchPage{Items: items, More: truncated, NextOffset: offset + min(limit, len(rss.Channel.Items))}, nil
}
