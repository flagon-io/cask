package catalog

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

type posterTarget struct{ source, record, path string }

// Resolve opaque keys against an inventory snapshot. Neither clients nor
// upstream image URL fields can choose the host, path or query string.
func indexPosters(items []contract.Item) map[string]posterTarget {
	targets := map[string]posterTarget{}
	for i := range items {
		item := &items[i]
		item.Genres = cleanGenres(item.Genres)
		if item.LocalPoster == "" && item.SourceRecordID == "" {
			continue
		}
		item.PosterID = fmt.Sprintf("%x", sha256.Sum256([]byte(item.ID)))
		targets[item.PosterID] = posterTarget{item.SourceID, item.SourceRecordID, item.LocalPoster}
	}
	return targets
}

func (s *Service) servePoster(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	s.mu.Lock()
	target, ok := s.cache.posters[r.PathValue("id")]
	cfg := s.config
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var reader io.ReadCloser
	if target.source == localID {
		reader = localPoster(s.library, target.path)
	} else {
		for _, src := range cfg.Sources {
			if src.ID == target.source {
				reader = s.remotePoster(ctx, src, target.record)
				break
			}
		}
	}
	if reader == nil {
		http.NotFound(w, r)
		return
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, contract.MaxPosterBytes+1))
	if err != nil || len(data) > contract.MaxPosterBytes {
		http.NotFound(w, r)
		return
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/jpeg", "image/png", "image/webp":
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

func localPoster(dir, path string) io.ReadCloser {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > contract.MaxPosterBytes {
		return nil
	}
	f, err := root.Open(path)
	if err != nil {
		return nil
	}
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		f.Close()
		return nil
	}
	return f
}

func (s *Service) remotePoster(ctx context.Context, src SourceConfig, id string) io.ReadCloser {
	base, err := url.Parse(src.URL)
	if err != nil {
		return nil
	}
	var target *url.URL
	switch src.Kind {
	case "plex":
		if !plexKey.MatchString(id) {
			return nil
		}
		target = base.JoinPath("photo", ":", "transcode")
		target.RawQuery = url.Values{"width": {"400"}, "height": {"600"}, "minSize": {"1"}, "upscale": {"0"}, "url": {"/library/metadata/" + id + "/thumb"}}.Encode()
	case "jellyfin", "emby":
		if (src.Kind == "jellyfin" && !jellyfinID.MatchString(id)) || (src.Kind == "emby" && !plexKey.MatchString(id)) {
			return nil
		}
		target = mediaBrowserBase(base, src.Kind).JoinPath("Items", id, "Images", "Primary")
		target.RawQuery = "maxWidth=400&maxHeight=600&quality=88"
	default:
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil
	}
	serverHeaders(req, src, nil)
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp")
	res, err := s.client.Do(req)
	if err != nil {
		return nil
	}
	if res.StatusCode != 200 || res.ContentLength > contract.MaxPosterBytes {
		res.Body.Close()
		return nil
	}
	return res.Body
}
