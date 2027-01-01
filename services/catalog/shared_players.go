package catalog

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func playerIdentity(item contract.Item) string {
	if item.TMDBID > 0 {
		return strconv.Itoa(item.TMDBID)
	}
	return item.PlaybackAlias
}

// Treat Plex paths as untrusted strings. Never open them, match on a basename,
// or use a playback alias as permission to import, replace or remove a file.
func linkSharedPlayers(library string, d snapshot) {
	if len(d.files) == 0 {
		return
	}
	root := filepath.ToSlash(library)
	if mapped := os.Getenv("CASK_PLEX_LIBRARY_ROOT"); mapped != "" {
		root = strings.ReplaceAll(mapped, "\\", "/")
	}
	root = strings.TrimRight(root, "/")
	if root == "" || path.Clean(root) != root || (!path.IsAbs(root) && !(len(root) >= 2 && root[1] == ':')) {
		return
	}
	type key struct{ kind, path string }
	local := map[string]*contract.Item{}
	for i := range d.items {
		v := &d.items[i]
		if v.SourceID == localID {
			local[strings.TrimPrefix(v.ID, localID+":")] = v
		}
	}
	files := map[key]*contract.Item{}
	for _, v := range d.files {
		item := local[v.titleID]
		if item == nil {
			continue
		}
		p := filepath.ToSlash(v.path)
		if item.Kind == "series" {
			pieces := strings.SplitN(p, "/", 3)
			if len(pieces) != 3 || item.LooseSeries {
				continue
			}
			p = pieces[0] + "/" + pieces[1]
		}
		k := key{item.Kind, root + "/" + p}
		if prev, ok := files[k]; ok && prev != item {
			files[k] = nil
		} else {
			files[k] = item
		}
	}
	matches := map[*contract.Item][]*contract.Item{}
	for i := range d.items {
		remote := &d.items[i]
		var match *contract.Item
		for _, raw := range remote.SharedPaths {
			p := strings.TrimRight(strings.ReplaceAll(raw, "\\", "/"), "/")
			m := files[key{remote.Kind, p}]
			if m == nil || match != nil && m != match {
				match = nil
				break
			}
			match = m
		}
		remote.SharedPaths = nil
		if match != nil {
			matches[match] = append(matches[match], remote)
		}
	}
	for item, others := range matches {
		tmdb, tvdb := item.TMDBID, item.TVDBID
		conflict := false
		for _, other := range others {
			if tmdb > 0 && other.TMDBID > 0 && tmdb != other.TMDBID || tvdb > 0 && other.TVDBID > 0 && tvdb != other.TVDBID {
				conflict = true
				break
			}
			tmdb = max(tmdb, other.TMDBID)
			tvdb = max(tvdb, other.TVDBID)
		}
		if conflict {
			continue
		}
		alias := item.ID
		if tmdb > 0 {
			alias = strconv.Itoa(tmdb)
		}
		item.PlaybackAlias = alias
		for _, other := range others {
			other.PlaybackAlias = alias
		}
	}
	for _, v := range d.files {
		if item := local[v.titleID]; item != nil && v.providerID == "" && positiveID(item.PlaybackAlias) > 0 {
			v.playerAlias = item.Kind + "-" + item.PlaybackAlias
		}
	}
}
