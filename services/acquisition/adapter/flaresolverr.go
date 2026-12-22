package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	errProxy = errors.New("FlareSolverr did not return a valid feed response. Check the service URL and source access.")
	errFeed  = errors.New("Expected an XML feed. Check the indexer's API endpoint and access permissions.")
	// Bound concurrent browser work across Torznab and Newznab in this process.
	browserSlots = make(chan struct{}, 2)
)

func flareEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || strings.ContainsAny(u.Path, "\\\x00\r\n") {
		return nil, errors.New("Use an HTTP or HTTPS FlareSolverr address without credentials, query or fragment")
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/v1") {
		u = u.JoinPath("v1")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}

func (s *indexerAdapter) Validate(c Connection) error {
	if c.FlareSolverrURL == "" {
		return nil
	}
	_, err := flareEndpoint(c.FlareSolverrURL)
	return err
}

type feedResponse struct {
	Status   string `json:"status"`
	Solution struct {
		URL      string `json:"url"`
		Status   int    `json:"status"`
		Response string `json:"response"`
	} `json:"solution"`
}

// Only the adapter constructs the feed URL. No sessions, arbitrary commands,
// upstream cookies or supplied headers cross the service boundary.
func (s *indexerAdapter) readFeed(ctx context.Context, raw string, target *url.URL) ([]byte, error) {
	proxy, err := flareEndpoint(raw)
	if err != nil {
		return nil, err
	}
	select {
	case browserSlots <- struct{}{}:
		defer func() { <-browserSlots }()
	case <-ctx.Done():
		return nil, errProxy
	}
	budget := 30 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-time.Second)
	}
	if budget < time.Second {
		return nil, errProxy
	}
	body, err := json.Marshal(struct {
		Command string `json:"cmd"`
		URL     string `json:"url"`
		Timeout int64  `json:"maxTimeout"`
	}{"request.get", target.String(), budget.Milliseconds()})
	if err != nil {
		return nil, errProxy
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, proxy.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errProxy
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Transport: s.client.Transport, CheckRedirect: s.client.CheckRedirect, Timeout: budget + time.Second}
	driver := httpDriver{client: client}
	data, _, err := driver.read(req)
	var out feedResponse
	if err != nil || json.Unmarshal(data, &out) != nil || out.Status != "ok" {
		return nil, errProxy
	}
	if out.Solution.Status != http.StatusOK {
		return nil, errFeed
	}
	// The external service can navigate redirects. Never accept a result
	// from another endpoint or a different query as an authorized feed.
	final, err := url.Parse(out.Solution.URL)
	if err != nil || final.User != nil || !strings.EqualFold(final.Scheme, target.Scheme) || !strings.EqualFold(final.Host, target.Host) || final.EscapedPath() != target.EscapedPath() || final.RawQuery != target.RawQuery || final.Fragment != "" {
		return nil, errors.New("FlareSolverr returned a different destination. Configure the final API URL directly.")
	}
	return feedXML(out.Solution.Response)
}

// Chromium renders application/xml in a viewer and text/plain in a pre.
// Unwrap only those containers. The normal strict caps/RSS decoder still
// validates the document before any release can be considered.
func feedXML(raw string) ([]byte, error) {
	data := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if strings.HasPrefix(data, "<?xml") || strings.HasPrefix(data, "<rss") || strings.HasPrefix(data, "<caps") {
		return []byte(data), nil
	}
	if !strings.HasPrefix(data, "<html") {
		return nil, errFeed
	}
	const source = `<div id="webkit-xml-viewer-source-xml">`
	if _, rest, ok := strings.Cut(data, source); ok {
		dec := xml.NewDecoder(strings.NewReader(rest))
		var feed struct{ XMLName xml.Name }
		if dec.Decode(&feed) != nil || (feed.XMLName.Local != "rss" && feed.XMLName.Local != "caps") || !strings.HasPrefix(strings.TrimSpace(rest[dec.InputOffset():]), "</div>") {
			return nil, errFeed
		}
		return []byte(rest[:dec.InputOffset()]), nil
	}
	if _, rest, ok := strings.Cut(data, "<body><pre"); ok {
		_, content, ok := strings.Cut(rest, ">")
		escaped, after, end := strings.Cut(content, "</pre>")
		if ok && end && !strings.Contains(escaped, "<") && strings.TrimSpace(after) == "</body></html>" {
			return []byte(html.UnescapeString(escaped)), nil
		}
	}
	return nil, errFeed
}
