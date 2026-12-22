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
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// The colon keeps the built-in source outside configurable connection IDs.
const localID = "cask:library"

var localName = regexp.MustCompile(`(?i)^(.+?)(?:\s+\(([0-9]{4})\))?(?:\s+\{tmdb-([1-9][0-9]{0,9})\})?$`)
var complexEpisode = regexp.MustCompile(`(?i)^(?:e[0-9]|[ ._-]+(?:e[0-9]|[0-9]{1,3}(?:[^0-9]|$)))`)
var episodeLabel = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])S([0-9]{1,4})E([0-9]{1,5})`)

// WithLibrary enables read-only inventory at construction, before serving traffic.
func (s *Service) WithLibrary(path string) *Service {
	s.library = path
	return s
}

func localScan(ctx context.Context, dir string) (contract.Source, []contract.Item) {
	source := contract.Source{ID: localID, Name: "Cask library", Kind: "local", Status: "connected"}
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer root.Close()
		items, e := readLibrary(ctx, root)
		if e == nil {
			source.Records = len(items)
			return source, items
		}
	}
	source.Status = "unavailable"
	source.Message = "Could not finish scanning the library. Check the mount, permissions and size."
	return source, nil
}

func readLibrary(ctx context.Context, root *os.Root) ([]contract.Item, error) {
	items := []contract.Item{}
	indices := map[string]int{}
	// Read in bounded batches rather than allocating a directory's entire contents.
	remaining := 250000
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
					media := ""
					switch strings.ToLower(name) {
					case "movies":
						media = "movie"
					case "tv", "tv shows", "series":
						media = "series"
					default:
						continue
					}
					if err := scan(path, media, "", 1); err != nil {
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
					if err := scan(path, kind, next, depth+1); err != nil {
						return err
					}
					continue
				}
				switch strings.ToLower(filepath.Ext(name)) {
				case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".webm", ".m2ts":
				default:
					continue
				}
				if kind == "series" && (group == "" || !episodeLabel.MatchString(name)) {
					continue
				}
				info, e := entry.Info()
				if e != nil {
					return e
				}
				if !info.Mode().IsRegular() || info.Size() == 0 {
					continue
				}
				label := group
				if label == "" {
					label = strings.TrimSuffix(name, filepath.Ext(name))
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
				key := fmt.Sprintf("%s:%x", localID, sha256.Sum256([]byte(kind+"/"+folderRoot(folder)+"/"+label)))
				idx, exists := indices[key]
				if !exists {
					idx = len(items)
					indices[key] = idx
					items = append(items, contract.Item{ID: key, SourceID: localID, Kind: kind, Title: strings.TrimSpace(parts[1]), Year: year, TMDBID: int(id), FileState: "has_files", FileCount: new(int)})
				}
				record := &items[idx]
				(*record.FileCount)++
				if kind == "series" {
					matches := episodeLabel.FindAllStringSubmatchIndex(name, -1)
					match := matches[0]
					if len(matches) != 1 || complexEpisode.MatchString(name[match[1]:]) {
						record.AmbiguousEpisodes = true
						continue
					}
					season, _ := strconv.Atoi(name[match[2]:match[3]])
					episode, _ := strconv.Atoi(name[match[4]:match[5]])
					if record.LocalEpisodes == nil {
						record.LocalEpisodes = map[[2]int]bool{}
					}
					record.LocalEpisodes[[2]int{season, episode}] = true
				}
			}
		}
	}
	err := scan(".", "", "", 0)
	return items, err
}

func folderRoot(path string) string {
	first, _, _ := strings.Cut(path, string(os.PathSeparator))
	return first
}
