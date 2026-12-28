package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxMatchBytes = 32 << 20

var matchKey = regexp.MustCompile(`^cask:library:[a-f0-9]{64}$`)
var digest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var metadataPoster = regexp.MustCompile(`^https://image\.tmdb\.org/t/p/w342/[A-Za-z0-9_-]+\.(jpg|png|webp)$`)

type savedMatch struct {
	EditionKeys map[string][2]string     `json:"edition_keys,omitempty"`
	MovieKeys   [2]string                `json:"movie_keys,omitzero"`
	Plan        *contract.LibraryRefresh `json:"refresh_plan,omitempty"`
	Metadata    *contract.LocalMetadata  `json:"metadata,omitempty"`
	Anchor      string                   `json:"anchor"`
	Revision    string                   `json:"revision"`
	Kind        string                   `json:"kind"`
	TMDBID      int                      `json:"tmdb_id"`
	Title       string                   `json:"title"`
	Year        int                      `json:"year"`
	TVDBID      int                      `json:"tvdb_id"`
	Genres      []string                 `json:"genres,omitempty"`
}

func matchDigest(values ...string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(values, "\x00"))))
}
func (s *Service) matchPath() string {
	return filepath.Join(filepath.Dir(s.configPath), "library-matches.json")
}
func (s *Service) loadMatches() error {
	if s.configPath == "" {
		return nil
	}
	f, err := os.Open(s.matchPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("cannot read local library matches")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxMatchBytes+1))
	if err != nil || len(b) > maxMatchBytes || json.Unmarshal(b, &s.matches) != nil || s.matches == nil {
		return errors.New("invalid local library matches")
	}
	for id, m := range s.matches {
		if !matchKey.MatchString(id) || !ident.ValidV7(m.Revision) || !digest.MatchString(m.Anchor) || !m.valid() {
			return errors.New("invalid saved title match")
		}
	}
	return nil
}
func (m savedMatch) valid() bool {
	if len(m.EditionKeys) > 0 {
		if m.Kind != "movie" || m.TMDBID == 0 || len(m.EditionKeys) < 2 || m.MovieKeys != [2]string{} {
			return false
		}
		for cut, pair := range m.EditionKeys {
			if medianame.EditionLabel(cut) == "" || !digest.MatchString(pair[0]) || pair[1] != "" && (!digest.MatchString(pair[1]) || pair[0] == pair[1]) {
				return false
			}
		}
	}
	if m.MovieKeys != [2]string{} && (m.Kind != "movie" || m.TMDBID == 0 || !digest.MatchString(m.MovieKeys[0]) || !digest.MatchString(m.MovieKeys[1]) || m.MovieKeys[0] == m.MovieKeys[1]) {
		return false
	}
	if p := m.Plan; p != nil && (m.Metadata == nil || p.Frequency != "daily" && p.Frequency != "weekly" || p.Last.IsZero() || p.Next.IsZero()) {
		return false
	}
	if v := m.Metadata; v != nil {
		if m.TMDBID == 0 || m.Year < 1000 || utf8.RuneCountInString(v.Overview) > 1600 ||
			len(v.PosterURL) > 512 || v.PosterURL != "" && !metadataPoster.MatchString(v.PosterURL) ||
			v.RuntimeMinutes < 0 || v.RuntimeMinutes >= 10000 ||
			v.SeasonCount < 0 || v.SeasonCount >= 1000 || v.Rating < 0 || v.Rating > 10 {
			return false
		}
	}
	return (m.Kind == "movie" || m.Kind == "series") && m.TMDBID >= 0 && m.TMDBID <= 2147483647 && m.TVDBID >= 0 && m.TVDBID <= 2147483647 && m.Year >= 0 && m.Year <= 9999 && (m.TMDBID == 0 || strings.TrimSpace(m.Title) != "")
}

// Maps are immutable once published. Neither playback history nor file IDs
// depend on a match. Both cached and fresh availability apply the same links.
func (s *Service) applyMatches(items []contract.Item, files map[string]*localVideo) {
	s.mu.Lock()
	saved := s.matches
	s.mu.Unlock()
	providers := map[string]string{}
	for i := range items {
		item := &items[i]
		m, ok := saved[item.ID]
		if !ok {
			continue
		}
		embedded := item.MetadataToken != ""
		if embedded {
			item.MetadataToken = matchDigest(item.MetadataToken, m.Revision)
			if m.TMDBID != item.TMDBID || m.Metadata == nil {
				continue
			}
		} else if item.MatchToken != "" {
			item.MatchToken = matchDigest(item.MatchToken, m.Revision)
		} else {
			continue
		}
		same := m.Anchor == item.MatchAnchor
		if m.MovieKeys != [2]string{} {
			same = !embedded && item.MovieKey != "" && (m.MovieKeys[0] == item.MovieKey || m.MovieKeys[1] == item.MovieKey)
		}
		if len(m.EditionKeys) > 0 {
			same = !embedded && m.matchesEditions(*item, "")
		}
		if !same || m.Kind != item.Kind || m.TMDBID == 0 {
			continue
		}
		item.LocalTitle, item.Title = item.Title, m.Title
		item.Metadata = m.Metadata
		item.RefreshPlan = m.Plan
		item.Year, item.Genres = m.Year, m.Genres
		if embedded {
			continue
		}
		item.MetadataToken = matchDigest("metadata", item.MatchToken)
		item.TMDBID, item.TVDBID = m.TMDBID, m.TVDBID
		providers[strings.TrimPrefix(item.ID, localID+":")] = fmt.Sprintf("%s-%d", m.Kind, m.TMDBID)
	}
	for _, file := range files {
		if id, ok := providers[file.titleID]; ok {
			file.providerID = id
		}
	}
}

func (s *Service) registerMatches(mux *http.ServeMux, token string) {
	s.registerRefreshQueue(mux, token)
	s.registerMovieExchange(mux, token)
	mux.Handle("PUT /v1/library/matches", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("X-Cask-Admin") != "true" {
			w.WriteHeader(403)
			return
		}
		var edits []contract.VerifiedMatch
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		d.DisallowUnknownFields()
		if d.Decode(&edits) != nil || d.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		status := s.saveMatches(ctx, edits)
		w.WriteHeader(status)
		if status == 200 {
			_ = json.NewEncoder(w).Encode(contract.MatchResult{Updated: len(edits)})
		}
	})))
}

func (s *Service) saveMatches(ctx context.Context, edits []contract.VerifiedMatch) int {
	if len(edits) < 1 || len(edits) > 12 {
		return 400
	}
	if s.library == "" || s.configPath == "" {
		return 503
	}
	if !s.matchMu.TryLock() {
		return 409
	}
	defer s.matchMu.Unlock()
	src, items := localScan(ctx, s.library)
	if src.Status != "connected" {
		return 503
	}
	s.applyMatches(items, nil)
	current := make(map[string]contract.Item, len(items))
	type key struct {
		kind string
		id   int
	}
	owners := map[key]string{}
	for _, item := range items {
		current[item.ID] = item
		if item.TMDBID != 0 {
			owners[key{item.Kind, item.TMDBID}] = item.ID
		}
	}
	s.mu.Lock()
	next := maps.Clone(s.matches)
	s.mu.Unlock()
	if next == nil {
		next = map[string]savedMatch{}
	}
	now := time.Now().UTC()
	for _, e := range edits {
		item, ok := current[e.ItemID]
		token := item.MatchToken
		if e.Refresh {
			token = item.MetadataToken
		}
		prior := next[e.ItemID]
		if e.Scheduled {
			if !e.Refresh || e.Frequency != "" || e.TMDBID <= 0 || !prior.due(e.LocalMatchChange, now) || item.RefreshPlan == nil {
				return 412
			}
			token = prior.queueToken()
		}
		if !ok || item.Kind != e.Kind || token == "" || token != e.Token {
			return 412
		}
		delete(current, e.ItemID)
		if e.Frequency != "" && (!e.Refresh || e.TMDBID <= 0 || e.TMDBID != item.TMDBID) {
			return 400
		}
		if e.Frequency == "manual" {
			if item.RefreshPlan == nil {
				return 409
			}
			rev, err := ident.NewV7()
			if err != nil {
				return 503
			}
			prior.Plan = nil
			prior.Revision = rev
			next[e.ItemID] = prior
			continue
		}
		if e.Refresh {
			if e.TMDBID == 0 {
				if item.MatchToken != "" || item.Metadata == nil || e.Metadata != nil {
					return 409
				}
			} else if item.TMDBID != e.TMDBID || e.Metadata == nil || item.TVDBID != 0 && e.TVDBID != 0 && item.TVDBID != e.TVDBID {
				return 409
			}
			// Refreshing a display snapshot cannot add or replace a provider
			// link, even if the upstream detail now includes a TVDB ID.
			e.TVDBID = item.TVDBID
		} else if e.Metadata != nil || e.TMDBID == 0 && item.LocalTitle == "" {
			return 409
		} else if e.TMDBID > 0 {
			k := key{e.Kind, e.TMDBID}
			if id := owners[k]; id != "" && id != item.ID {
				return 409
			}
			owners[k] = item.ID
		}
		rev, err := ident.NewV7()
		if err != nil {
			return 503
		}
		// Keep a revision on unlink so a stale review cannot reapply an old match.
		m := savedMatch{Metadata: e.Metadata, Anchor: item.MatchAnchor, Revision: rev, Kind: e.Kind, TMDBID: e.TMDBID, Title: e.Title, TVDBID: e.TVDBID, Year: e.Year, Genres: cleanGenres(e.Genres)}
		if e.Refresh && e.TMDBID > 0 {
			m.MovieKeys = prior.MovieKeys
			m.EditionKeys = prior.EditionKeys
			frequency := e.Frequency
			if frequency == "" && item.RefreshPlan != nil {
				frequency = item.RefreshPlan.Frequency
			}
			if frequency != "" {
				days := 1
				if frequency == "weekly" {
					days = 7
				}
				m.Plan = &contract.LibraryRefresh{Frequency: frequency, Last: now, Next: now.AddDate(0, 0, days)}
			}
		}
		if !e.Refresh && e.TMDBID > 0 && len(item.EditionKeys) > 1 {
			m.EditionKeys = map[string][2]string{}
			for cut, key := range item.EditionKeys {
				m.EditionKeys[cut] = [2]string{key, ""}
			}
		}
		if !m.valid() {
			return 400
		}
		next[item.ID] = m
	}
	return s.publishMatches(ctx, next)
}

func (s *Service) publishMatches(ctx context.Context, next map[string]savedMatch) int {
	if ctx.Err() != nil || savePrivate(s.matchPath(), next, maxMatchBytes) != nil {
		return 503
	}
	s.mu.Lock()
	s.matches = next
	s.generation++
	s.cache = snapshot{}
	s.mu.Unlock()
	return 200
}
