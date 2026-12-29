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
	issueNumber = regexp.MustCompile(`#([0-9]{1,5})(?:[^0-9.]|$)`)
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
	totals    []int
	numbers   map[[2]int]bool
	ambiguous bool
}

func newCollectionGroup(kind, folder string) *collectionGroup {
	g := &collectionGroup{numbers: map[[2]int]bool{}}
	name := filepath.Base(folder)
	if parent := filepath.Dir(folder); parent != "." {
		g.Creator = filepath.Base(parent)
	}
	if m := expectedTag.FindStringSubmatch(name); m != nil {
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
func (g *collectionGroup) add(kind, stem, format string, disc int, empty bool) {
	g.Files++
	if !slices.Contains(g.Formats, format) {
		g.Formats = append(g.Formats, format)
	}
	if empty {
		g.State = "conflict"
		return
	}
	if kind == "books" || kind == "magazines" {
		return
	}
	match := unitNumber.FindStringSubmatch(stem)
	if kind == "comics" && strings.Contains(stem, "#") {
		match = issueNumber.FindStringSubmatch(stem)
	}
	if match == nil {
		g.ambiguous = true
		return
	}
	n, _ := strconv.Atoi(match[1])
	key := [2]int{disc, n}
	if disc < 1 || n < 1 || g.numbers[key] || len(g.totals) > 0 && (disc > len(g.totals) || n > g.totals[disc-1]) {
		g.State = "conflict"
		return
	}
	g.numbers[key] = true
}
func (g *collectionGroup) finish(kind string) contract.CollectionEntry {
	slices.Sort(g.Formats)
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

// Scan only the requested root. Never open media, follow links or accept
// user-supplied paths. Keep an incomplete scan out of the saved snapshot.
func scanCollection(ctx context.Context, library, kind string) ([]contract.CollectionEntry, error) {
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
				if kind == "music" || kind == "audiobooks" {
					if m := discFolder.FindStringSubmatch(filepath.Base(folder)); m != nil {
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
				groups[base].add(kind, stem, format, disc, info.Size() == 0)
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
