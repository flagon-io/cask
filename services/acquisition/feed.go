package acquisition

import (
	"context"
	"net/http"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func (s *Service) registerFeed(mux *http.ServeMux, token string) {
	mux.Handle("POST /v1/movie/feed", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.FeedQuery
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		page, err := s.feedPage(r.Context(), in)
		respond(w, page, err)
	})))
}

func (s *Service) feedPage(ctx context.Context, q contract.FeedQuery) (contract.FeedPage, error) {
	var empty contract.FeedPage
	const limit = contract.FeedPageSize
	if q.Kind != "movie" && q.Kind != "series" || q.Offset < 0 || q.Offset%limit != 0 || q.Offset >= limit*contract.MaxFeedPages*contract.MaxFeedWindows {
		return empty, fail(400, "Invalid feed query")
	}
	conns, _ := s.selectConnections(func(c savedConnection) bool { return c.binding() == q.SourceBinding })
	if len(conns) != 1 {
		return empty, fail(409, "Source changed")
	}
	c := conns[0]
	pages := c.FeedPages
	if pages == 0 {
		pages = contract.FeedPageLimit
	}
	if c.FeedHourlyLimit > 0 {
		// Even a small hourly allowance must permit a complete feed window.
		pages = min(pages, c.FeedHourlyLimit)
	}
	maxPages := pages
	if c.ResumeFeed {
		maxPages *= contract.MaxFeedWindows
	}
	if q.Offset >= maxPages*limit {
		return empty, fail(400, "Feed page exceeds this source’s limit")
	}
	driver, _, _ := s.registry.Get(c.Kind)
	reader, ok := driver.(adapter.FeedReader)
	if !ok {
		return empty, fail(409, "Source does not offer recent releases")
	}
	category := c.categories(q.Kind == "series")
	ctx, cancel := context.WithTimeout(ctx, c.readTimeout())
	defer cancel()
	if err := s.reserveQuery(c, feedQuery); err != nil {
		if hold, ok := err.(budgetHold); ok {
			return contract.FeedPage{Source: c.Name, BudgetResetsAt: hold.until.Format(time.RFC3339)}, nil
		}
		return empty, fail(429, err.Error())
	}
	var items []adapter.Release
	var more bool
	var err error
	if c.RSSHistoryDays > 0 {
		var p adapter.SearchPage
		p, err = s.rssPage(ctx, c, indexerRequest{limit: limit, offset: q.Offset, category: category})
		items, more = p.Items, p.More
	} else {
		items, more, err = reader.Recent(ctx, c.driverConnection(), category, limit, q.Offset)
	}
	if len(items) > limit {
		err = fail(503, "Invalid feed size")
	}
	s.observeSource(ctx, c, sourceFeed, err)
	if err != nil {
		return empty, fail(503, "Release feed unavailable")
	}
	page := contract.FeedPage{Resume: c.ResumeFeed, PageLimit: pages, Source: c.Name, Items: []contract.FeedNotice{}, More: more}
	for _, v := range items {
		title := adapter.CleanTitle(c.driverConnection(), v.Title)
		if title == "" || v.Identity == "" || v.TMDBID < 0 {
			continue
		}
		page.Items = append(page.Items, contract.FeedNotice{Mirror: feedMirror(v, title), Key: adapter.OpaqueID(q.SourceBinding, v.Identity), Title: title, TMDBID: v.TMDBID})
	}
	return page, nil
}

func feedMirror(v adapter.Release, title string) string {
	switch v.Protocol {
	case "torrent":
		hash := v.InfoHash
		if hash == "" {
			hash = adapter.MagnetHash(v.Magnet)
		}
		if hash != "" {
			return adapter.OpaqueID("feed/torrent", hash)
		}
	case "usenet":
		if name := words(title); name != "" {
			return adapter.OpaqueID("feed/usenet", name)
		}
	}
	return ""
}
