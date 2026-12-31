package catalog

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/catalog/contract"
)

var collectionFormats = map[string][]string{
	"music":      {"flac", "alac", "mp3", "m4a", "opus", "ogg", "wav", "aac", "aiff"},
	"audiobooks": {"m4b", "m4a", "mp3", "flac", "opus", "ogg", "aac"},
	"books":      {"epub", "pdf", "mobi", "azw3", "fb2"},
	"magazines":  {"pdf", "epub", "cbz", "cbr"},
	"comics":     {"cbz", "cbr", "cb7", "pdf"},
}
var (
	discFolder  = regexp.MustCompile(`(?i)^(?:cd|disc|disk|part)[ _.-]*([0-9]{1,3})$`)
	unitNumber  = regexp.MustCompile(`(?i)^(?:(?:track|chapter|part|issue)[ ._-]*)?#?([0-9]{1,5})(?:[^0-9]|$)`)
	expectedTag = regexp.MustCompile(`(?i)\s*\[(tracks|chapters|issues)-([0-9+]+)\]$`)
	providerTag = regexp.MustCompile(`(?i)\s*\{(mbid|isbn|comicvine)-([0-9a-fx-]+)\}$`)
	releaseUUID = regexp.MustCompile(`(?i)^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

func validISBN(s string) bool {
	if len(s) != 10 && len(s) != 13 {
		return false
	}
	sum := 0
	for i, c := range s {
		n := int(c - '0')
		if len(s) == 10 && i == 9 && (c == 'X' || c == 'x') {
			n = 10
		} else if n < 0 || n > 9 {
			return false
		}
		if len(s) == 10 {
			sum += n * (10 - i)
		} else {
			sum += n * (1 + 2*(i%2))
		}
	}
	if len(s) == 10 {
		return sum%11 == 0
	}
	return (strings.HasPrefix(s, "978") || strings.HasPrefix(s, "979")) && sum%10 == 0
}

type collectionGroup struct {
	contract.CollectionEntry
	totals      []int
	numbers     map[[2]int]bool
	issues      []issueSpan
	firstIssue  int
	readings    []orderedFile
	fractional  map[string]bool
	ambiguous   bool
	tagTotals   map[int]int
	tagDiscs    int
	highestDisc int
}

func newCollectionGroup(kind, folder string) *collectionGroup {
	g := &collectionGroup{numbers: map[[2]int]bool{}}
	name := filepath.Base(folder)
	if parent := filepath.Dir(folder); parent != "." {
		g.Creator = filepath.Base(parent)
	}
	g.firstIssue = 1
	if m := issueRange.FindStringSubmatch(name); kind == "comics" && m != nil {
		start, _ := strconv.Atoi(m[1])
		end, _ := strconv.Atoi(m[2])
		name = strings.TrimSuffix(name, m[0])
		if end < start || end-start >= 10000 {
			g.State = "conflict"
		} else {
			g.firstIssue = start
			g.Expected = end - start + 1
			g.totals = []int{g.Expected}
		}
	} else if m := expectedTag.FindStringSubmatch(name); m != nil {
		name = strings.TrimSuffix(name, m[0])
		unit := map[string]string{"music": "tracks", "audiobooks": "chapters", "comics": "issues"}[kind]
		if !strings.EqualFold(unit, m[1]) {
			g.State = "conflict"
		}
		for _, v := range strings.Split(m[2], "+") {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 10000-g.Expected || len(g.totals) >= 100 {
				g.State = "conflict"
				break
			}
			g.totals = append(g.totals, n)
			g.Expected += n
		}
	}
	if m := providerTag.FindStringSubmatch(name); m != nil {
		name = strings.TrimSuffix(name, m[0])
		provider, id := strings.ToLower(m[1]), strings.ToLower(m[2])
		ok := false
		switch kind {
		case "music":
			ok = provider == "mbid" && releaseUUID.MatchString(id)
		case "books", "audiobooks":
			id = strings.ReplaceAll(id, "-", "")
			ok = provider == "isbn" && validISBN(id)
		case "comics":
			n, err := strconv.Atoi(id)
			ok = provider == "comicvine" && err == nil && n > 0
			id = strconv.Itoa(n)
		}
		if ok {
			g.ProviderID = provider + ":" + id
		} else {
			g.State = "conflict"
		}
	}
	g.Title = strings.TrimSpace(name)
	if g.Title == "" {
		g.Title = filepath.Base(folder)
		g.State = "conflict"
	}
	return g
}
func (g *collectionGroup) add(kind, stem, format string, disc int, explicitDisc, empty bool, t collectionTags) {
	g.Files++
	if !slices.Contains(g.Formats, format) {
		g.Formats = append(g.Formats, format)
	}
	if empty {
		g.State = "conflict"
		return
	}
	if kind == "music" || kind == "audiobooks" || format == "epub" || format == "fb2" || kind == "comics" && format == "cbz" {
		g.mergeTags(t)
	}
	if kind == "books" || kind == "magazines" {
		return
	}
	if kind == "comics" {
		g.addIssues(stem, format, t.Issue)
		return
	}
	match := unitNumber.FindStringSubmatch(stem)
	n := 0
	if match != nil {
		n, _ = strconv.Atoi(match[1])
	}
	if t.Disc > 0 {
		if explicitDisc && disc != t.Disc {
			g.State = "conflict"
		}
		disc = t.Disc
	}
	g.highestDisc = max(g.highestDisc, disc)
	if t.Discs > 0 {
		if t.Discs > 100 || g.tagDiscs != 0 && t.Discs != g.tagDiscs || len(g.totals) > 0 && len(g.totals) != t.Discs {
			g.State = "conflict"
		}
		g.tagDiscs = t.Discs
	}
	if t.Track > 0 {
		if match != nil && n != t.Track {
			g.State = "conflict"
		}
		n = t.Track
	}
	if t.Tracks > 0 {
		if g.tagTotals == nil {
			g.tagTotals = map[int]int{}
		}
		if prior := g.tagTotals[disc]; prior != 0 && prior != t.Tracks {
			g.State = "conflict"
		}
		g.tagTotals[disc] = t.Tracks
	}
	if match == nil && n == 0 {
		g.ambiguous = true
		return
	}
	key := [2]int{disc, n}
	if disc < 1 || n < 1 || g.numbers[key] || len(g.totals) > 0 && (disc > len(g.totals) || n > g.totals[disc-1]) {
		g.State = "conflict"
		return
	}
	if kind == "audiobooks" {
		g.readings = append(g.readings, orderedFile{int64(disc)*100000 + int64(n), stem + "." + format})
	}
	g.numbers[key] = true
}
func (g *collectionGroup) finish(kind string) contract.CollectionEntry {
	slices.Sort(g.Formats)
	if kind == "comics" {
		g.finishIssues()
		return g.CollectionEntry
	}
	if kind == "audiobooks" && g.Files > 1 && !g.ambiguous && g.State == "" {
		g.setReadingOrder()
	}
	if g.Metadata != nil && g.Files > 1 {
		g.Metadata.ChapterTitles = nil
	}
	if g.tagDiscs > 0 && g.highestDisc > g.tagDiscs {
		g.State = "conflict"
	}
	// Chapter markers in one container describe its contents, not file positions.
	if kind == "audiobooks" && g.Files == 1 && g.Metadata != nil && g.Metadata.Chapters > 0 {
		if g.State == "" {
			g.State = "complete"
			if g.Expected == 0 {
				g.State = "unverified"
			} else if g.Expected != g.Metadata.Chapters {
				g.State = "conflict"
			}
		}
		return g.CollectionEntry
	}
	if len(g.totals) == 0 && len(g.tagTotals) > 0 {
		count := max(g.highestDisc, g.tagDiscs)
		if count > 100 || count < 1 {
			g.State = "conflict"
		} else if len(g.tagTotals) == count {
			for d := 1; d <= count; d++ {
				total := g.tagTotals[d]
				if total == 0 || total > 10000-g.Expected {
					g.State = "conflict"
					break
				}
				g.totals = append(g.totals, total)
				g.Expected += total
			}
		}
	}
	for d, n := range g.tagTotals {
		if len(g.totals) > 0 && (d < 1 || d > len(g.totals) || g.totals[d-1] != n) {
			g.State = "conflict"
		}
	}
	for pos := range g.numbers {
		if n := g.tagTotals[pos[0]]; n > 0 && pos[1] > n {
			g.State = "conflict"
		}
	}
	if g.State != "" {
		return g.CollectionEntry
	}
	if kind == "books" || kind == "magazines" {
		g.State = "complete"
		return g.CollectionEntry
	}
	if g.ambiguous || len(g.totals) == 0 {
		g.State = "unverified"
		return g.CollectionEntry
	}
	g.Missing = g.Expected - len(g.numbers)
	g.State = "complete"
	if g.Missing > 0 {
		g.State = "incomplete"
		for i, count := range g.totals {
			for n := 1; n <= count && len(g.Gaps) < 20; n++ {
				if !g.numbers[[2]int{i + 1, n}] {
					label := strconv.Itoa(n)
					if len(g.totals) > 1 {
						label = strconv.Itoa(i+1) + "." + label
					}
					g.Gaps = append(g.Gaps, label)
				}
			}
		}
	}
	return g.CollectionEntry
}

var errCollection = errors.New("collection unavailable or scan limit exceeded")

// The filename-only scanner uses the same grouping rules as a tag scan.
func scanCollection(ctx context.Context, library, kind string) ([]contract.CollectionEntry, error) {
	return scanWithTags(ctx, library, kind, nil)
}

// Only visit the requested shelf. Never take a path from an API caller.
func scanWithTags(ctx context.Context, library, kind string, cache *tagCache) ([]contract.CollectionEntry, error) {
	formats, ok := collectionFormats[kind]
	if !ok || library == "" {
		return nil, errCollection
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, errCollection
	}
	defer root.Close()
	groups := map[string]*collectionGroup{}
	remaining := 250000
	found := false
	var walk func(*os.Root, string, int) error
	walk = func(dir *os.Root, folder string, depth int) error {
		if depth > 8 {
			return errCollection
		}
		d, err := dir.Open(".")
		if err != nil {
			return errCollection
		}
		defer d.Close()
		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			batch, err := d.ReadDir(128)
			if err == io.EOF {
				return nil
			}
			remaining -= len(batch)
			if err != nil || remaining < 0 {
				return errCollection
			}
			for _, e := range batch {
				name := e.Name()
				if strings.HasPrefix(name, ".") || e.Type()&fs.ModeSymlink != 0 {
					continue
				}
				if depth == 0 && !strings.EqualFold(name, kind) {
					continue
				}
				if !utf8.ValidString(name) {
					return errCollection
				}
				if e.IsDir() {
					next := filepath.Join(folder, name)
					if depth == 0 {
						if found {
							return errCollection
						}
						found = true
						next = ""
					}
					sub, err := dir.OpenRoot(name)
					if err != nil {
						return errCollection
					}
					err = walk(sub, next, depth+1)
					sub.Close()
					if err != nil {
						return err
					}
					continue
				}
				ext := filepath.Ext(name)
				format := strings.TrimPrefix(strings.ToLower(ext), ".")
				if depth == 0 || !slices.Contains(formats, format) {
					continue
				}
				info, err := e.Info()
				if err != nil {
					return errCollection
				}
				if !info.Mode().IsRegular() {
					continue
				}
				stem := strings.TrimSuffix(name, ext)
				base, disc := folder, 1
				explicitDisc := false
				if kind == "music" || kind == "audiobooks" {
					if m := discFolder.FindStringSubmatch(filepath.Base(folder)); m != nil {
						explicitDisc = true
						disc, _ = strconv.Atoi(m[1])
						base = filepath.Dir(folder)
					}
				}
				if kind == "books" {
					base = filepath.Join(folder, stem)
				} else if base == "" || base == "." {
					base = stem
				}
				var issue *collectionGroup
				if kind == "magazines" {
					issue = magazineIssue(folder, stem)
					base = "file:" + filepath.Join(folder, stem)
					if issue.ProviderID != "" {
						base = issue.ProviderID
					}
				}
				if len(base) > 1024 {
					return errCollection
				}
				if groups[base] == nil {
					if len(groups) >= 20000 {
						return errCollection
					}
					if issue != nil {
						groups[base] = issue
					} else {
						groups[base] = newCollectionGroup(kind, base)
					}
				} else if issue != nil {
					// Keep one entry for all copies of a numbered issue.
					groups[base].State = "conflict"
				}
				tags, err := cache.read(ctx, dir, folder, name, kind, format, info)
				if err != nil {
					return err
				}
				group := groups[base]
				previous := len(group.readings)
				group.add(kind, stem, format, disc, explicitDisc, info.Size() == 0, tags)
				if len(group.readings) > previous {
					group.readings[previous].name = name
				}
			}
		}
	}
	if err := walk(root, "", 0); err != nil || !found {
		return nil, errCollection
	}
	items := make([]contract.CollectionEntry, 0, len(groups))
	providers := map[string]int{}
	for _, path := range slices.Sorted(maps.Keys(groups)) {
		g := groups[path]
		if id := g.ProviderID; id != "" {
			if i, ok := providers[id]; ok {
				items[i].State = "conflict"
				items[i].Missing, items[i].Gaps = 0, nil
				g.State = "conflict"
			}
			providers[id] = len(items)
		}
		items = append(items, g.finish(kind))
	}
	slices.SortStableFunc(items, func(a, b contract.CollectionEntry) int {
		if c := strings.Compare(a.Title, b.Title); c != 0 {
			return c
		}
		if c := strings.Compare(a.Creator, b.Creator); c != 0 {
			return c
		}
		return strings.Compare(a.ProviderID, b.ProviderID)
	})
	return items, nil
}
