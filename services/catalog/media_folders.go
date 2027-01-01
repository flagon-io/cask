package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Only explicit, direct children of the configured library may extend the
// standard roots. Use exact names for additions, including on Linux shares.
func mediaFolders() (map[string]string, error) {
	extra := map[string]string{}
	for _, in := range []struct{ key, kind string }{
		{"CASK_MOVIE_FOLDERS", "movie"}, {"CASK_TV_FOLDERS", "series"},
	} {
		for _, raw := range strings.Split(os.Getenv(in.key), ",") {
			name := strings.TrimSpace(raw)
			if name == "" {
				continue
			}
			if len(extra) >= 32 || !filepath.IsLocal(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\:\r\n\x00") || standardFolder(name) != "" || extra[name] != "" {
				return nil, errors.New("invalid or duplicate media folder")
			}
			extra[name] = in.kind
		}
	}
	return extra, nil
}

func standardFolder(name string) string {
	switch strings.ToLower(name) {
	case "movies":
		return "movie"
	case "tv", "tv shows", "series":
		return "series"
	}
	return ""
}
