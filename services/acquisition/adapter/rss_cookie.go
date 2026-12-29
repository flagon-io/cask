package adapter

import (
	"net/http"
	"net/url"
	"strings"
)

// ValidRSSCookie accepts request Cookie pairs only. Keep the credential
// separate from API keys, which the indexer sends as a query parameter.
func ValidRSSCookie(raw string) bool {
	if len(raw) == 0 || len(raw) > 4096 || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "\r\n\x00\t") {
		return false
	}
	pairs, err := http.ParseCookie(raw)
	if err != nil || len(pairs) == 0 || len(pairs) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, pair := range pairs {
		key := strings.ToLower(pair.Name)
		switch key {
		case "path", "domain", "expires", "max-age", "samesite", "secure", "httponly", "partitioned":
			return false
		}
		if seen[key] || pair.Value == "" || pair.Valid() != nil {
			return false
		}
		seen[key] = true
	}
	return true
}

func allowRSSCookie(c Connection, req *http.Request) bool {
	base := endpoint(c)
	return base != nil && base.Scheme == "https" && base.Hostname() != "" && base.User == nil &&
		req.Method == http.MethodGet && req.URL.Scheme == base.Scheme && strings.EqualFold(req.URL.Host, base.Host) &&
		req.URL.User == nil && c.FlareSolverrURL == "" && c.Secret == "" && c.Username == "" &&
		ValidRSSCookie(c.RSSCookie) && !containsRSSCookie(c.RSSCookie, req.URL.String())
}

// Do not pass reflected session material on to a client or display it as
// release metadata. Short numeric preferences can also be episode numbers,
// so match those with their cookie names.
func containsRSSCookie(raw, text string) bool {
	pairs, err := http.ParseCookie(raw)
	if err != nil {
		return true
	}
	for _, p := range pairs {
		if strings.Contains(text, p.Name+"="+p.Value) {
			return true
		}
		if len(p.Value) < 8 && strings.Trim(p.Value, "0123456789") == "" {
			continue
		}
		for _, v := range []string{p.Value, url.QueryEscape(p.Value), url.PathEscape(p.Value)} {
			if strings.Contains(text, v) {
				return true
			}
		}
	}
	return false
}
