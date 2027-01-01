package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) registerPlayerPreferences(mux *http.ServeMux, token string) {
	for _, method := range []string{"GET", "PUT"} {
		mux.Handle(method+" /v1/playback/player-preferences", auth.RequireService(token, http.HandlerFunc(s.servePlayerPreferences)))
	}
}

func (s *Service) servePlayerPreferences(w http.ResponseWriter, r *http.Request) {
	subject := r.Header.Get("X-Cask-Subject")
	if subject == "" || len(subject) > 256 {
		http.Error(w, "Forbidden", 403)
		return
	}
	key := sha256.Sum256([]byte(subject))
	var pref contract.PlayerPreferences
	if r.Method == "PUT" {
		options := []string{"cask", "plex", "jellyfin", "emby"}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		dec.DisallowUnknownFields()
		if dec.Decode(&pref) != nil || dec.Decode(new(any)) != io.EOF || !slices.Contains(options, pref.Preferred) || !slices.Contains(options, pref.Fallback) || pref.Preferred == pref.Fallback {
			http.Error(w, "Choose two different players", 400)
			return
		}
	}
	db, err := s.progressStore()
	if err == nil {
		if r.Method == "GET" {
			err = db.QueryRowContext(r.Context(), "SELECT preferred, fallback FROM player_preferences WHERE viewer=?", key[:]).Scan(&pref.Preferred, &pref.Fallback)
			if errors.Is(err, sql.ErrNoRows) {
				pref = contract.PlayerPreferences{Preferred: "cask", Fallback: "plex"}
				err = nil
			}
		} else {
			_, err = db.ExecContext(r.Context(), `INSERT INTO player_preferences(viewer,preferred,fallback) VALUES(?,?,?)
 ON CONFLICT(viewer) DO UPDATE SET preferred=excluded.preferred, fallback=excluded.fallback`, key[:], pref.Preferred, pref.Fallback)
		}
	}
	if err != nil {
		http.Error(w, "Player preferences unavailable", 503)
		return
	}
	connectionResponse(w, pref, nil)
}

// Keep live server checks independent from local startup. The caller may
// open the local video immediately, even when a remote connection times out.
func (s *Service) filePlayers(ctx context.Context, d snapshot, v *localVideo) (contract.FilePlayers, error) {
	out := contract.FilePlayers{Players: []contract.PlayerLink{}, Unavailable: []string{}}
	s.mu.Lock()
	cfg, generation := s.config, s.generation
	s.mu.Unlock()
	var local contract.Item
	for _, row := range d.items {
		if row.ID == localID+":"+v.titleID {
			local = row
			break
		}
	}
	if local.ID == "" {
		return out, errNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	type result struct {
		players     []contract.PlayerLink
		unavailable bool
	}
	results := make([]result, len(cfg.Sources))
	var wg sync.WaitGroup
	for i, src := range cfg.Sources {
		if src.Kind != "plex" && src.Kind != "jellyfin" && src.Kind != "emby" {
			continue
		}
		wg.Go(func() {
			r := &results[i]
			if src.Kind == "plex" {
				u, err := url.Parse(src.URL)
				if err != nil {
					r.unavailable = true
					return
				}
				if _, err = plexSections(ctx, s.client, src, u); err != nil {
					r.unavailable = true
					return
				}
			}
			for _, link := range local.Players {
				if link.SourceID != src.ID || link.Kind != src.Kind {
					continue
				}
				if v.track.Episode == 0 {
					r.players = append(r.players, link)
					continue
				}
				var count *int
				for _, record := range d.items {
					if record.SourceID == src.ID && record.SourceRecordID == link.RecordID {
						count = record.FileCount
						break
					}
				}
				ids := map[[2]int]string{}
				found := s.indexEpisodes(ctx, src, link.RecordID, count, ids)
				if found == nil {
					if src.Kind == "plex" {
						r.unavailable = true
					}
					continue
				}
				key := [2]int{v.track.Season, v.track.Episode}
				if ep, ok := episodePlayer(cfg, link, ids[key]); ok {
					r.players = append(r.players, ep)
				}
			}
		})
	}
	wg.Wait()
	if !s.sameSeasonGeneration(generation) {
		return out, errPersistence
	}
	for i, r := range results {
		if r.unavailable {
			out.Unavailable = append(out.Unavailable, strings.TrimSpace(cfg.Sources[i].Name))
			continue
		}
		out.Players = append(out.Players, r.players...)
	}
	return out, nil
}
