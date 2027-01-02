package catalog

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// The colon keeps the built-in source outside configurable connection IDs.
const localID = "cask:library"

var localName = regexp.MustCompile(`(?i)^(.+?)(?:\s+\(([0-9]{4})\))?(?:\s+\{tmdb-([1-9][0-9]{0,9})\})?$`)

// WithLibrary enables read-only inventory at construction, before serving traffic.
func (s *Service) WithLibrary(path string) *Service {
	s.library = path
	return s
}

func localScan(ctx context.Context, dir string) (contract.Source, []contract.Item) {
	return indexLibrary(ctx, dir, nil)
}

var errIncompleteLibrary = errors.New("library scan skipped unreadable or deeply nested entries")

func indexLibrary(ctx context.Context, dir string, files map[string]*localVideo) (contract.Source, []contract.Item) {
	source := contract.Source{ID: localID, Name: "Cask library", Kind: "local", Status: "connected"}
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer root.Close()
		items, e := readLibrary(ctx, root, files, nil)
		if e == nil || errors.Is(e, errIncompleteLibrary) {
			if e != nil {
				source.Status = "unavailable"
				source.Message = "Some library entries could not be scanned. Check folder depth and permissions."
			}
			source.Records = len(items)
			return source, items
		}
	}
	source.Status = "unavailable"
	source.Message = "Could not finish scanning the library. Check the mount, permissions and size."
	return source, nil
}

func readLibrary(ctx context.Context, root *os.Root, files map[string]*localVideo, index *videoIndexScan) ([]contract.Item, error) {
	extra, err := mediaFolders()
	if err != nil {
		return nil, err
	}
	items := []contract.Item{}
	indices := map[string]int{}
	posters := map[string]string{}
	folders := map[string]string{}
	fingerprints := map[string][]string{}
	sequences := map[string]movieSequence{}
	// Read in bounded batches rather than allocating a directory's entire contents.
	remaining := 250000
	// A browse scan can use verified siblings. The persistent file index
	// must still roll back on incomplete walks to avoid inferring removals.
	var incomplete bool
	skip := func() bool {
		if index != nil || ctx.Err() != nil || remaining < 0 {
			return false
		}
		incomplete = true
		return true
	}
	var scan func(string, string, string, int) error
	scan = func(folder, kind, group string, depth int) error {
		if depth > 8 {
			return errors.New("library nesting limit reached")
		}
		d, err := root.Open(folder)
		if err != nil {
			return err
		}
		defer d.Close()
		if index != nil && index.watch != nil {
			index.watch.observe(d)
		}
		var cuts []os.FileInfo
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			batch, err := d.ReadDir(128)
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			remaining -= len(batch)
			if remaining < 0 {
				return errors.New("library entry limit reached")
			}
			for _, entry := range batch {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || entry.Type()&fs.ModeSymlink != 0 {
					continue
				}
				path := filepath.Join(folder, name)
				if depth == 0 {
					if !entry.IsDir() {
						continue
					}
					media := standardFolder(name)
					if media == "" {
						media = extra[name]
						if media == "" {
							continue
						}
						delete(extra, name)
					}
					if index != nil {
						index.folders = append(index.folders, name)
					}
					if err := scan(path, media, "", 1); err != nil && !skip() {
						return err
					}
					continue
				}
				if entry.IsDir() {
					switch strings.ToLower(name) {
					case "sample", "samples", "extras", "trailers", "featurettes", "behind the scenes", "deleted scenes":
						continue
					}
					next := group
					if depth == 1 {
						next = name
					}
					if err := scan(path, kind, next, depth+1); err != nil && !skip() {
						return err
					}
					continue
				}
				if depth == 2 && group != "" {
					switch strings.ToLower(name) {
					case "poster.jpg", "poster.jpeg", "poster.png", "poster.webp":
						if entry.Type().IsRegular() && (posters[folder] == "" || path < posters[folder]) {
							posters[folder] = path
						}
						continue
					}
				}
				switch strings.ToLower(filepath.Ext(name)) {
				case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".webm", ".m2ts":
				default:
					continue
				}
				season, episode, labelled, exact := medianame.Episode(name)
				end := 0
				if kind == "series" && labelled && !exact {
					if span, ok := medianame.Combined(name); ok {
						season, episode, end, exact = span.Season, span.First, span.Last, true
					}
				}
				label := group
				loose := kind == "series" && group == ""
				if loose && labelled {
					label = looseSeriesLabel(name)
				}
				var part moviePart
				if kind == "movie" {
					part = parseMoviePart(name, group)
					if part.number > 0 {
						info, err := entry.Info()
						if err != nil {
							if skip() {
								continue
							}
							return err
						}
						if !info.Mode().IsRegular() {
							continue
						}
						part.path, part.info = path, info
						label := group
						if label == "" {
							label = part.stem
						}
						id := contract.LibraryItemID(kind, folderRoot(folder), label)
						sequences[id] = append(sequences[id], part)
						if index != nil {
							continue
						}
					}
				}
				if index != nil {
					info, e := entry.Info()
					if e != nil {
						return e
					}
					if info.Mode().IsRegular() {
						issue := ""
						switch {
						case info.Size() == 0:
							issue = "empty"
						case kind == "series" && (label == "" || !labelled):
							issue = "unlabelled"
						case kind == "series" && !exact:
							issue = "ambiguous"
						}
						scope := ""
						if kind == "series" && issue == "" {
							scope = filepath.Join(folderRoot(folder), label, strconv.Itoa(season))
							if loose {
								scope = "loose/" + scope
							}
						}
						if err := index.add(ctx, path, kind, issue, info, scope, episode, max(episode, end)); err != nil {
							return err
						}
					}
					continue
				}
				if kind == "series" && (label == "" || !labelled) {
					continue
				}
				info, e := entry.Info()
				if e != nil {
					if skip() {
						continue
					}
					return e
				}
				if !info.Mode().IsRegular() || info.Size() == 0 {
					continue
				}
				if label == "" {
					label = strings.TrimSuffix(name, filepath.Ext(name))
					if part.number > 0 {
						label = part.stem
					}
				}
				parts := localName.FindStringSubmatch(strings.TrimSpace(label))
				if len(parts) != 4 || len(parts[1]) > 500 {
					continue
				}
				id, _ := strconv.ParseInt(parts[3], 10, 64)
				if id > 2147483647 {
					id = 0
				}
				year, _ := strconv.Atoi(parts[2])
				identity := label
				if loose {
					// A folder with this exact title may also exist. A slash
					// cannot occur in an actual directory name.
					identity = "loose/" + label
				}
				key := contract.LibraryItemID(kind, folderRoot(folder), identity)
				idx, exists := indices[key]
				if !exists {
					idx = len(items)
					indices[key] = idx
					if group != "" {
						folders[key] = filepath.Join(folderRoot(folder), group)
					}
					items = append(items, contract.Item{ID: key, SourceID: localID, Kind: kind, LooseSeries: loose, Title: strings.TrimSpace(parts[1]), Year: year, TMDBID: int(id), FileState: "has_files", FileCount: new(int)})
				}
				record := &items[idx]
				var edition string
				if kind == "movie" {
					if *record.FileCount == 0 {
						record.MovieKey = movieKey(path, info)
					} else {
						record.MovieKey = ""
					}
					edition = medianame.LibraryEdition(name)
					if edition == "" && depth == 2 && year > 0 && group != "" {
						// A version name must repeat the exact movie folder. Keep
						// transfer of ownership restricted to canonical filenames.
						if suffix, ok := strings.CutPrefix(strings.TrimSuffix(name, filepath.Ext(name)), group+" - "); ok {
							edition = medianame.EditionID(suffix)
						}
					}
					id := edition
					// Match a group of cuts only when every file is directly in
					// the film folder and repeats its exact name and a distinct cut.
					if id != "" && depth == 2 && year > 0 && parts[3] == "" && strings.TrimSuffix(name, filepath.Ext(name)) == group+" {edition-"+medianame.EditionLabel(id)+"}" {
						if k := movieKey(path, info); k != "" && !slices.ContainsFunc(cuts, func(prior os.FileInfo) bool { return os.SameFile(prior, info) }) && record.EditionKeys[id] == "" {
							cuts = append(cuts, info)
							if record.EditionKeys == nil {
								record.EditionKeys = map[string]string{}
							}
							record.EditionKeys[id] = k
						}
					}
					if id != "" && !slices.Contains(record.MovieEditions, id) {
						record.MovieEditions = append(record.MovieEditions, id)
					}
				}
				untagged := parts[3] == "" && !strings.Contains(strings.ToLower(label+" "+name), "{tmdb-")
				if record.Title != "" && (record.TMDBID > 0 || untagged) {
					fingerprints[key] = append(fingerprints[key], fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d:%d", path, info.Size(), info.ModTime().UnixNano())))))
				}
				(*record.FileCount)++
				record.Recent = max(record.Recent, info.ModTime().Unix())
				record.Added = record.Recent
				if kind == "series" {
					if !exact {
						record.AmbiguousEpisodes = true
						continue
					}
					if record.IndexedEpisodes == nil {
						record.IndexedEpisodes = map[[2]int]bool{}
					}
					for n := episode; n <= max(episode, end); n++ {
						if record.IndexedEpisodes[[2]int{season, n}] {
							record.DuplicateEpisodes = true
						}
						record.IndexedEpisodes[[2]int{season, n}] = true
					}
				}
				if files != nil {
					if kind == "movie" {
						season, episode = 0, 0
					}
					if kind == "movie" || (season >= 0 && episode > 0) {
						indexVideo(files, *record, path, info, season, episode, end, edition)
					}
				}
			}
		}
	}
	err = scan(".", "", "", 0)
	if len(extra) > 0 && err == nil {
		return nil, errors.New("configured media folder unavailable")
	}
	if index != nil && err == nil {
		for _, parts := range sequences {
			ok := parts.ordered()
			for _, part := range parts {
				issue := ""
				if part.info.Size() == 0 {
					issue = "empty"
				} else if !ok {
					issue = "parts"
				}
				if err := index.add(ctx, part.path, "movie", issue, part.info, "", 0, 0); err != nil {
					return nil, err
				}
			}
		}
	}
	for i := range items {
		item := &items[i]
		item.LocalPoster = posters[folders[item.ID]]
		sequences[item.ID].playback(item, files)
		stamps := fingerprints[item.ID]
		if item.TMDBID > 0 && len(stamps) == *item.FileCount {
			// The tag belongs to the title. A new episode or file upgrade
			// invalidates a pending review, but keeps already saved metadata.
			slices.Sort(stamps)
			item.MatchAnchor = matchDigest("embedded", item.ID)
			item.MetadataToken = matchDigest(item.MatchAnchor, strings.Join(stamps, ""))
			continue
		}
		if len(stamps) != *item.FileCount || item.MoviePartIssue || item.Kind == "movie" && *item.FileCount != 1 && item.MovieParts != *item.FileCount && len(item.EditionKeys) != *item.FileCount {
			continue
		}
		slices.Sort(stamps)
		item.MatchAnchor = stamps[0]
		if item.MovieParts > 0 {
			item.MatchAnchor = matchDigest("movie-parts", item.ID, strings.Join(stamps, ""))
		} else if item.Kind == "movie" && *item.FileCount > 1 {
			keys := make([]string, 0, len(item.EditionKeys))
			for _, key := range item.EditionKeys {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			item.MatchAnchor = matchDigest("editions", item.ID, strings.Join(keys, ""))
		}
		if item.LooseSeries {
			// No show directory can vouch for new files in a shared root.
			item.MatchAnchor = matchDigest("loose-series", item.ID, strings.Join(stamps, ""))
		} else if item.Kind == "series" {
			// Bind a show to its directory so adding a new episode keeps the match.
			info, err := root.Lstat(folders[item.ID])
			if err != nil || !info.IsDir() {
				if skip() {
					continue
				}
				return nil, errors.New("series directory changed")
			}
			item.MatchAnchor = seriesAnchor(info, item.ID)
		}
		item.MatchToken = matchDigest(item.ID, item.MatchAnchor, strings.Join(stamps, ""))
	}
	if err == nil && incomplete {
		err = errIncompleteLibrary
	}
	return items, err
}

var looseExtra = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:sample|trailer|featurette|extras?)(?:[^a-z0-9]|$)`)

func looseSeriesLabel(name string) string {
	label := medianame.EpisodeLabel(name)
	if label == "" || looseExtra.MatchString(name) {
		return ""
	}
	parts := localName.FindStringSubmatch(label)
	if len(parts) != 4 || medianame.Words(parts[1]) == "" {
		return ""
	}
	// Never let a stray or conflicting tag outside the title identify a show.
	if tags := strings.Count(strings.ToLower(name), "{tmdb-"); tags > 0 {
		id, err := strconv.ParseInt(parts[3], 10, 32)
		if err != nil || id <= 0 || tags != 1 {
			return ""
		}
	}
	return label
}

func folderRoot(path string) string {
	first, _, _ := strings.Cut(path, string(os.PathSeparator))
	return first
}
