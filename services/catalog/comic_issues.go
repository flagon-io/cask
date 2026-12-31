package catalog

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Ranges must be explicit. Never infer a collection from a year or a
// numbered chapter title. A second # is valid only as the range endpoint.
var comicLabel = regexp.MustCompile(`^([0-9]{1,5})(?:-#?([0-9]{1,5})|\.([0-9]{1,4}))?(?:[ _]+(?:- +)?[\p{L}(\[][^#]*)?$`)
var comicPrefix = regexp.MustCompile(`(?i)^issue[ ._-]*`)

type issueSpan struct{ first, last int }

func (g *collectionGroup) addIssues(stem string) {
	_, label, marked := strings.Cut(stem, "#")
	if !marked {
		// Keep existing numbered files such as "Issue 2" and "01 - Pilot".
		label = comicPrefix.ReplaceAllString(stem, "")
	}
	m := comicLabel.FindStringSubmatch(label)
	if m == nil {
		g.ambiguous = true
		return
	}
	first, _ := strconv.Atoi(m[1])
	if m[3] != "" {
		// Decimal issues are supplemental. Compare as exact decimal text.
		fraction := strings.TrimRight(m[3], "0")
		key := strconv.Itoa(first) + "." + fraction
		if fraction == "" || g.fractional[key] || g.Expected > 0 && first > g.Expected {
			g.State = "conflict"
			return
		}
		if g.fractional == nil {
			g.fractional = map[string]bool{}
		}
		g.fractional[key] = true
		return
	}
	last := first
	if m[2] != "" {
		last, _ = strconv.Atoi(m[2])
		if last <= first {
			g.State = "conflict"
			return
		}
	}
	if first < 1 || g.Expected > 0 && last > g.Expected {
		g.State = "conflict"
		return
	}
	g.issues = append(g.issues, issueSpan{first, last})
}

// Keep one interval per file even for large collected editions.
func (g *collectionGroup) finishIssues() {
	slices.SortFunc(g.issues, func(a, b issueSpan) int { return a.first - b.first })
	covered, end := 0, 0
	for _, span := range g.issues {
		if span.first <= end {
			g.State = "conflict"
			return
		}
		covered += span.last - span.first + 1
		end = span.last
	}
	if g.State != "" || len(g.totals) > 1 {
		g.State = "conflict"
		return
	}
	if g.ambiguous || g.Expected == 0 {
		g.State = "unverified"
		return
	}
	g.Missing = g.Expected - covered
	g.State = "complete"
	if g.Missing == 0 {
		return
	}
	g.State = "incomplete"
	next := 1
	for _, span := range append(g.issues, issueSpan{first: g.Expected + 1}) {
		for n := next; n < span.first && len(g.Gaps) < 20; n++ {
			g.Gaps = append(g.Gaps, strconv.Itoa(n))
		}
		next = span.last + 1
	}
}
