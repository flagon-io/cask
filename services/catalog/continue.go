package catalog

import (
	"cmp"
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Read viewer state separately from the shared library snapshot. Only current
// file generations can be resumed. Never attach progress to cached tracks.
func (s *Service) continueWatching(ctx context.Context, data snapshot, subject string) ([]contract.ContinueItem, []contract.ContinueItem, error) {
	if subject == "" || len(data.files) == 0 {
		return nil, nil, nil
	}
	db, err := s.progressStore()
	if err != nil {
		return nil, nil, err
	}
	viewer := sha256.Sum256([]byte(subject))
	rows, err := db.QueryContext(ctx, `SELECT video,seconds,duration,completed,revision,updated_at
 FROM playback_progress WHERE viewer=? AND seconds>0`, viewer[:])
	if err != nil {
		return nil, nil, errPersistence
	}
	defer rows.Close()
	type viewing struct {
		track contract.PlaybackTrack
		at    time.Time
	}
	latest := map[string]viewing{}
	type episode struct {
		title          string
		season, number int
	}
	watched := map[episode]bool{}
	finishedFiles := map[string]bool{}
	paused := map[string]*contract.PlaybackProgress{}
	for rows.Next() {
		var id string
		var p contract.PlaybackProgress
		if rows.Scan(&id, &p.Seconds, &p.Duration, &p.Completed, &p.Revision, &p.UpdatedAt) != nil {
			return nil, nil, errPersistence
		}
		v := data.files[id]
		if v == nil {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, p.UpdatedAt)
		if err != nil {
			return nil, nil, errPersistence
		}
		t := v.track
		if p.Completed {
			finishedFiles[id] = true
			for n := t.Episode; n <= max(t.Episode, t.EpisodeEnd); n++ {
				watched[episode{v.titleID, t.Season, n}] = true
			}
		} else {
			paused[id] = &p
		}
		if before, ok := latest[v.titleID]; !ok || at.After(before.at) || at.Equal(before.at) && id < before.track.ID {
			t.Progress = &p
			latest[v.titleID] = viewing{t, at}
		}
	}
	if rows.Err() != nil {
		return nil, nil, errPersistence
	}
	if len(latest) == 0 {
		return nil, nil, nil
	}

	// Select the next distinct episode, preferring larger versions as in the
	// playlist. Never skip over a known gap or replay a completed episode.
	following := map[string]contract.PlaybackTrack{}
	for _, v := range data.files {
		last, ok := latest[v.titleID]
		if !ok || !last.track.Progress.Completed || last.track.Episode == 0 {
			continue
		}
		t := v.track
		if (last.track.Season == 0 && t.Season != 0) || t.Season < last.track.Season || t.Season == last.track.Season && t.Episode <= max(last.track.Episode, last.track.EpisodeEnd) {
			continue
		}
		if other, exists := following[v.titleID]; !exists || compareTracks(t, other) < 0 {
			following[v.titleID] = t
		}
	}
	var entries, history []viewingEntry
	for i, item := range data.items {
		if item.SourceID != localID {
			continue
		}
		id := strings.TrimPrefix(item.ID, localID+":")
		last, ok := latest[id]
		if !ok {
			continue
		}
		// A finished title remains in personal history even without a next file.
		public := contract.Item{ID: item.ID, SourceID: item.SourceID, Title: item.Title, Kind: item.Kind, Year: item.Year, FileState: item.FileState}
		history = append(history, viewingEntry{contract.ContinueItem{Item: public, Track: last.track}, last.at})
		t := last.track
		if t.Progress.Completed {
			if t.MoviePart > 0 {
				next := data.files[t.NextPartID]
				if next == nil || next.titleID != id || next.track.MoviePart != t.MoviePart+1 || finishedFiles[t.NextPartID] {
					continue
				}
				t = next.track
			} else {
				n, ok := following[id]
				if !ok || !((n.Season == t.Season && n.Episode == max(t.Episode, t.EpisodeEnd)+1) || (t.Season > 0 && n.Season == t.Season+1 && n.Episode == 1)) || watched[episode{id, n.Season, n.Episode}] {
					continue
				}
				t = n
			}
			// Rewatching the previous file must not hide a saved position
			// on the next file. Attach it only to this viewer's copy.
			t.Progress = paused[t.ID]
		}
		if group := data.groups[i]; group != nil && group.primary == i {
			item = group.project(item)
		}
		entries = append(entries, viewingEntry{contract.ContinueItem{Item: item, Track: t}, last.at})
	}
	return recentViewings(entries, 12), recentViewings(history, 50), nil
}

type viewingEntry struct {
	item contract.ContinueItem
	at   time.Time
}

func recentViewings(entries []viewingEntry, limit int) []contract.ContinueItem {
	slices.SortFunc(entries, func(a, b viewingEntry) int {
		return cmp.Or(b.at.Compare(a.at), cmp.Compare(a.item.Item.ID, b.item.Item.ID))
	})
	out := make([]contract.ContinueItem, 0, min(limit, len(entries)))
	for _, v := range entries[:min(limit, len(entries))] {
		out = append(out, v.item)
	}
	return out
}
