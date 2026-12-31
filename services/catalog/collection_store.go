package catalog

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const collectionSchema = `CREATE TABLE IF NOT EXISTS library_collections (
 kind TEXT PRIMARY KEY, items BLOB NOT NULL, history BLOB NOT NULL
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS collection_metadata (
 kind TEXT NOT NULL, fingerprint BLOB NOT NULL, tags BLOB NOT NULL,
 PRIMARY KEY(kind,fingerprint)
) WITHOUT ROWID`

func (s *Service) collection(ctx context.Context, kind string, scan bool) (contract.CollectionPage, error) {
	out := contract.CollectionPage{Kind: kind, Items: []contract.CollectionEntry{}, History: []contract.CollectionCheck{}}
	if _, ok := collectionFormats[kind]; !ok || s.library == "" {
		return out, errCollection
	}
	if scan {
		if !s.collectionMu.TryLock() {
			return out, errCollection
		}
		defer s.collectionMu.Unlock()
	}
	db, err := s.progressStore()
	if err != nil {
		return out, err
	}
	var data, history []byte
	err = db.QueryRowContext(ctx, "SELECT items,history FROM library_collections WHERE kind=?", kind).Scan(&data, &history)
	if err == nil {
		if json.Unmarshal(history, &out.History) != nil || !scan && json.Unmarshal(data, &out.Items) != nil {
			return out, errPersistence
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, errPersistence
	}
	if !scan {
		return out, nil
	}
	cache, err := loadCollectionTags(ctx, db, kind)
	if err != nil {
		return out, err
	}
	items, err := scanWithTags(ctx, s.library, kind, cache)
	if err != nil {
		return out, err
	}
	out.Items = items
	check := contract.CollectionCheck{CheckedAt: time.Now().UTC().Format(time.RFC3339Nano), Titles: len(items)}
	for _, item := range items {
		check.Files += item.Files
		if item.Metadata != nil {
			check.Pending += item.Metadata.Pending
		}
		switch item.State {
		case "complete":
			check.Complete++
		case "incomplete":
			check.Incomplete++
		case "conflict":
			check.Conflicts++
		}
	}
	previous := data
	data, err = json.Marshal(items)
	if err != nil {
		return out, errPersistence
	}
	// Consecutive identical inventories share a single history entry.
	if bytes.Equal(previous, data) && len(out.History) > 0 {
		out.History = out.History[1:]
	}
	out.History = append([]contract.CollectionCheck{check}, out.History...)
	out.History = out.History[:min(20, len(out.History))]
	history, err = json.Marshal(out.History)
	if err != nil {
		return out, errPersistence
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := cache.save(ctx, tx, kind); err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO library_collections(kind,items,history) VALUES(?,?,?)
 ON CONFLICT(kind) DO UPDATE SET items=excluded.items,history=excluded.history`, kind, data, history)
	if err == nil && watchable(kind) {
		_, err = tx.ExecContext(ctx, "UPDATE publication_settings SET failed=0 WHERE kind=? AND failed=1", kind)
	}
	if err == nil {
		err = tx.Commit()
	}
	return out, err
}

func (s *Service) serveCollection(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Get("offset") == "" {
		offset, err = 0, nil
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if _, ok := collectionFormats[kind]; !ok || err != nil || offset < 0 || offset > 20000 || len(search) > 400 {
		w.WriteHeader(422)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	out, err := s.collection(ctx, kind, r.Method == "POST")
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if watchable(kind) {
		db, err := s.progressStore()
		if err != nil {
			w.WriteHeader(503)
			return
		}
		settings, failed, err := readWatches(ctx, db, kind)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		out.Watches = publicationReport(kind, settings, out.Items, time.Now().UTC())
		out.Watches.Failed = failed
	}
	rows := out.Items
	out.Items = []contract.CollectionEntry{}
	for _, item := range rows {
		if q.Get("issues") == "true" && item.State == "complete" &&
			(item.Metadata == nil || item.Metadata.Pending+item.Metadata.Unreadable == 0) {
			continue
		}
		terms := item.Title + " " + item.Creator + " " + item.ProviderID
		if m := item.Metadata; m != nil {
			terms += " " + strings.Join([]string{m.Title, m.Creator, m.AlbumArtistID, strings.Join(m.AlbumArtistIDs, " "), m.ReleaseGroup, m.Language, m.Narrator, m.Publisher, strings.Join(m.Codecs, " "), strings.Join(m.ChapterTitles, " ")}, " ")
		}
		if search != "" && !strings.Contains(strings.ToLower(terms), search) {
			continue
		}
		if out.Total >= offset && len(out.Items) < 50 {
			out.Items = append(out.Items, item)
		}
		out.Total++
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
