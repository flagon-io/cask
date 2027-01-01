package catalog

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type localVideo struct {
	path, titleID, providerID, playerAlias string
	info                                   fs.FileInfo
	track                                  contract.PlaybackTrack
	mu                                     sync.Mutex
	format                                 *contract.PlaybackFormat
	embedded                               map[string]int // immutable after successful probe
}

func indexVideo(files map[string]*localVideo, item contract.Item, path string, info fs.FileInfo, season, episode, end int, edition string) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".mp4", ".m4v", ".webm", ".mkv", ".mov":
	default:
		return
	}
	id := contract.PlaybackFileID(path, info.Size(), info.ModTime().UnixNano())
	v := &localVideo{path: path, info: info, titleID: strings.TrimPrefix(item.ID, localID+":"), track: contract.PlaybackTrack{ID: id, Season: season, Episode: episode, EpisodeEnd: end, Container: ext[1:], Bytes: info.Size()}}
	if item.Kind == "movie" {
		v.track.Edition = medianame.EditionLabel(edition)
	}
	if item.TMDBID > 0 {
		v.providerID = fmt.Sprintf("%s-%d", item.Kind, item.TMDBID)
	}
	files[id] = v
}

// Pin the file before probing or streaming. An import replacing a file between
// indexing and playback must not serve different bytes under an old identifier.
func (v *localVideo) open(library string) (*os.File, error) {
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.OpenFile(v.path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(v.info, info) || info.Size() != v.info.Size() || !info.ModTime().Equal(v.info.ModTime()) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

func compareTracks(a, b contract.PlaybackTrack) int {
	// Keep extras selectable after the regular run, never as the default premiere.
	rank := func(t contract.PlaybackTrack) int {
		if t.Episode > 0 && t.Season == 0 {
			return 1
		}
		return 0
	}
	return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Season, b.Season), cmp.Compare(a.Episode, b.Episode), cmp.Compare(a.MoviePart, b.MoviePart), cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.ID, b.ID))
}

func (s *Service) playlist(files map[string]*localVideo, subject, key string) (contract.PlaybackList, error) {
	out := contract.PlaybackList{Tracks: []contract.PlaybackTrack{}}
	for _, v := range files {
		if key == v.titleID || key == v.providerID || key != "" && key == v.playerAlias {
			if len(out.Tracks) >= 5000 {
				return out, errors.New("Too many videos in this title")
			}
			out.Tracks = append(out.Tracks, v.track)
		}
	}
	if len(out.Tracks) == 0 {
		return out, nil
	}
	slices.SortFunc(out.Tracks, compareTracks)
	return out, s.loadProgress(subject, out.Tracks)
}

func (s *Service) registerPlayback(mux *http.ServeMux, token string) {
	register := func(route string, fn func(http.ResponseWriter, *http.Request, snapshot, string)) {
		mux.Handle(route, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			subject := r.Header.Get("X-Cask-Subject")
			if subject == "" || len(subject) > 256 {
				http.Error(w, "Forbidden", 403)
				return
			}
			data, err := s.inventory(r.Context())
			if err != nil {
				http.Error(w, "Library unavailable", 503)
				return
			}
			fn(w, r, data, subject)
		})))
	}
	s.registerPlayerPreferences(mux, token)
	register("GET /v1/playback/files/{id}/players", func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
		v := d.files[r.PathValue("id")]
		if v == nil {
			http.NotFound(w, r)
			return
		}
		out, err := s.filePlayers(r.Context(), d, v)
		connectionResponse(w, out, err)
	})
	register("GET /v1/playback/titles/{key}", func(w http.ResponseWriter, r *http.Request, d snapshot, subject string) {
		out, err := s.playlist(d.files, subject, r.PathValue("key"))
		connectionResponse(w, out, err)
	})
	register("PUT /v1/playback/files/{id}/progress", func(w http.ResponseWriter, r *http.Request, d snapshot, subject string) {
		id := r.PathValue("id")
		if d.files[id] == nil {
			http.NotFound(w, r)
			return
		}
		var in contract.PlaybackWrite
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid playback position", 400)
			return
		}
		p, err := s.savePosition(subject, id, in)
		if errors.Is(err, staleProgress) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
			return
		}
		connectionResponse(w, p, err)
	})
	s.registerSubtitleChanges(register)
	s.registerSubtitleSearch(register)
	s.registerSubtitleJobs(register)
	s.registerSubtitleAutomation(register)
	for _, operation := range []string{"format", "stream", "subtitles/{track}"} {
		register("GET /v1/playback/files/{id}/"+operation, func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
			v := d.files[r.PathValue("id")]
			if v == nil {
				http.NotFound(w, r)
				return
			}
			f, err := v.open(s.library)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			if track := r.PathValue("track"); track != "" {
				body, err := s.importedText(r.Context(), v.track.ID, track)
				if err != nil {
					http.Error(w, "Cannot read subtitle storage", 503)
					return
				}
				if body == "" {
					_, body = v.subtitles(s.library, track)
				}
				if body == "" {
					if _, err := v.probe(r.Context(), f); err == nil {
						if index, ok := v.embedded[track]; ok {
							body = embeddedVTT(r.Context(), f, index)
							if body == "" {
								http.Error(w, "Cannot read embedded text", 422)
								return
							}
						}
					}
				}
				if body == "" {
					http.NotFound(w, r)
					return
				}
				connectionResponse(w, contract.SubtitleFile{VTT: body}, nil)
				return
			}
			format, err := v.probe(r.Context(), f)
			if err != nil {
				http.Error(w, "Cannot inspect local video", 503)
				return
			}
			if operation == "format" {
				format.SubtitleSearch = canSearchSubtitles(r, v)
				sidecars, _ := v.subtitles(s.library, "")
				imported, err := s.importedTracks(r.Context(), v.track.ID)
				if err != nil {
					http.Error(w, "Cannot read subtitle storage", 503)
					return
				}
				format.SubtitleScanIncomplete = subtitleScanIncomplete(sidecars, format.Subtitles, imported)
				format.Subtitles = append(sidecars, format.Subtitles...)
				format.Subtitles = append(format.Subtitles, imported...)
				connectionResponse(w, format, nil)
				return
			}
			if format.Video == "" || format.MIME == "" {
				http.Error(w, "Unsupported video", 415)
				return
			}
			if r.URL.Query().Has("segment") {
				serveSegment(w, r, f, format)
				return
			}
			if strings.Contains(r.Header.Get("Range"), ",") {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", v.info.Size()))
				w.WriteHeader(416)
				return
			}
			w.Header().Set("Content-Type", format.MIME)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("ETag", `"`+v.track.ID+`"`)
			http.ServeContent(w, r, "video", v.info.ModTime(), f)
		})
	}
}
