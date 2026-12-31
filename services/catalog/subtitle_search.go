package catalog

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func searchable(v *localVideo) bool {
	t := v.track
	// A whole-film subtitle has no verified timing for an individual disc.
	return strings.HasPrefix(v.providerID, "movie-") && t.MoviePart == 0 || strings.HasPrefix(v.providerID, "series-") && t.Episode > 0 && (t.EpisodeEnd == 0 || t.EpisodeEnd == t.Episode)
}

func canSearchSubtitles(r *http.Request, v *localVideo) bool {
	return r.Header.Get("X-Cask-Admin") == "true" && searchable(v) && strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_API_KEY")) != ""
}

// Build only when requested. The snapshot is immutable and contains no viewer progress.
func indexSubtitles(items []contract.Item, files map[string]*localVideo) []contract.SubtitleVideo {
	local := map[string]contract.Item{}
	for _, item := range items {
		if item.SourceID == localID {
			local[strings.TrimPrefix(item.ID, localID+":")] = item
		}
	}
	out := make([]contract.SubtitleVideo, 0, len(files))
	for _, v := range files {
		item, ok := local[v.titleID]
		if !ok {
			continue
		}
		out = append(out, contract.SubtitleVideo{Title: item.Title, Year: item.Year, Track: v.track, Searchable: searchable(v)})
	}
	slices.SortFunc(out, func(a, b contract.SubtitleVideo) int {
		if c := cmp.Compare(a.Title, b.Title); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Year, b.Year); c != 0 {
			return c
		}
		return compareTracks(a.Track, b.Track)
	})
	return out
}

func (s *Service) registerSubtitleSearch(register func(string, func(http.ResponseWriter, *http.Request, snapshot, string))) {
	register("GET /v1/playback/subtitle-inventory", func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
		if r.Header.Get("X-Cask-Admin") != "true" {
			http.Error(w, "Forbidden", 403)
			return
		}
		if !slices.ContainsFunc(d.sources, func(src contract.Source) bool { return src.ID == localID && src.Status == "connected" }) {
			http.Error(w, "Library unavailable", 503)
			return
		}
		offset, err := strconv.Atoi(r.URL.Query().Get("offset"))
		if err != nil || offset < 0 {
			http.Error(w, "Invalid offset", 400)
			return
		}
		videos := d.subtitleIndex()
		start := min(offset, len(videos))
		connectionResponse(w, contract.SubtitleInventory{Total: len(videos), Videos: videos[start:min(start+100, len(videos))], Configured: strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_API_KEY")) != ""}, nil)
	})
	register("GET /v1/playback/files/{id}/subtitle-search", func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
		if r.Header.Get("X-Cask-Admin") != "true" {
			http.Error(w, "Forbidden", 403)
			return
		}
		v := d.files[r.PathValue("id")]
		if v == nil {
			http.NotFound(w, r)
			return
		}
		lang, kind := r.URL.Query().Get("language"), r.URL.Query().Get("kind")
		if !searchable(v) || !subtitleLanguage.MatchString(lang) || !slices.Contains([]string{"full", "forced", "accessible"}, kind) {
			http.Error(w, "Invalid search", 422)
			return
		}
		f, err := v.open(s.library)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		f.Close()
		results, err := searchSubtitles(r.Context(), http.DefaultTransport, strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_API_KEY")), v, lang, kind)
		if err != nil {
			http.Error(w, "Subtitle search unavailable", 503)
			return
		}
		results.DownloadsEnabled = downloadsEnabled()
		if results.DownloadsEnabled {
			results.ScheduleKey = subtitleScope(v, lang, kind)
		}
		connectionResponse(w, results, nil)
	})
}

var errProvider = errors.New("subtitle search unavailable")

func searchSubtitles(ctx context.Context, transport http.RoundTripper, key string, v *localVideo, lang, kind string) (contract.SubtitleSearch, error) {
	out := contract.SubtitleSearch{Results: []contract.SubtitleCandidate{}}
	if key == "" || !searchable(v) {
		return out, errProvider
	}
	media, id, _ := strings.Cut(v.providerID, "-")
	q := url.Values{"languages": {lang}, "order_by": {"download_count"}, "order_direction": {"desc"}, "foreign_parts_only": {"exclude"}}
	if lang == "pt-br" {
		q.Set("languages", "pt-BR")
	}
	if media == "series" {
		q.Set("parent_tmdb_id", id)
		q.Set("season_number", strconv.Itoa(v.track.Season))
		q.Set("episode_number", strconv.Itoa(v.track.Episode))
	} else {
		q.Set("tmdb_id", id)
		q.Set("type", "movie")
	}
	if kind == "forced" {
		q.Set("foreign_parts_only", "only")
	}
	if kind == "accessible" {
		q.Set("hearing_impaired", "only")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.opensubtitles.com/api/v1/subtitles?"+q.Encode(), nil)
	if err != nil {
		return out, errProvider
	}
	req.Header.Set("Api-Key", key)
	req.Header.Set("User-Agent", "Cask v1.0")
	req.Header.Set("Accept", "application/json")
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return out, errProvider
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return out, errProvider
	}
	var payload struct {
		Data []struct {
			Attributes struct {
				Files []struct {
					ID int `json:"file_id"`
				}
				Language   string
				Release    string
				URL        string
				Downloads  int  `json:"download_count"`
				Accessible bool `json:"hearing_impaired"`
				Forced     bool `json:"foreign_parts_only"`
			}
		}
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || json.Unmarshal(body, &payload) != nil || payload.Data == nil {
		return out, errProvider
	}
	local := subtitleWords(filepath.Base(v.path))
	for _, row := range payload.Data {
		a := row.Attributes
		if !strings.EqualFold(a.Language, lang) || a.Forced != (kind == "forced") || kind == "accessible" && !a.Accessible {
			continue
		}
		u, err := url.Parse(a.URL)
		if err != nil || u.Scheme != "https" || u.Host != "www.opensubtitles.com" || u.User != nil || !strings.Contains(u.Path, "/subtitles/") || len(a.URL) > 2048 {
			continue
		}
		u.RawQuery = ""
		u.Fragment = ""
		release := strings.TrimSpace(a.Release)
		if season, episode, labelled, exact := medianame.Episode(release); labelled && (media != "series" || !exact || season != v.track.Season || episode != v.track.Episode) {
			continue
		}
		if release == "" {
			release = "Subtitle release"
		}
		chars := []rune(release)
		out.Results = append(out.Results, contract.SubtitleCandidate{Release: string(chars[:min(len(chars), 180)]), URL: u.String(), Accessible: a.Accessible, Forced: a.Forced, Downloads: a.Downloads})
		if len(a.Files) == 1 && a.Files[0].ID > 0 {
			c := &out.Results[len(out.Results)-1]
			c.FileID = a.Files[0].ID
			c.Selection = subtitleSelection(v, lang, kind, *c)
		}
		scoreSubtitle(local, a.Release, &out.Results[len(out.Results)-1])
	}
	out.Results = rankSubtitles(out.Results)
	return out, nil
}
