package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Keep probes out of the SQLite transaction. Only commit new observations and
// evict stale tags together with a successful inventory. No paths are stored.
type collectionTags struct {
	Issue                                                                                         string
	Title, Creator, AlbumArtistID, ReleaseGroup, ProviderID, Language, Narrator, Publisher, Codec string
	Track, Tracks, Disc, Discs, Chapters                                                          int
	ChapterTitles                                                                                 []string
	Unreadable, Conflict                                                                          bool
	Pending                                                                                       bool `json:"-"`
}

type tagCache struct {
	previous, fresh map[string][]byte
	remaining       int
	until           time.Time
}

func loadCollectionTags(ctx context.Context, db *sql.DB, kind string) (*tagCache, error) {
	c := &tagCache{previous: map[string][]byte{}, fresh: map[string][]byte{}, remaining: 128}
	rows, err := db.QueryContext(ctx, "SELECT fingerprint,tags FROM collection_metadata WHERE kind=?", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var data []byte
		if err := rows.Scan(&key, &data); err != nil {
			return nil, err
		}
		c.previous[key] = data
	}
	return c, rows.Err()
}

func (c *tagCache) save(ctx context.Context, tx *sql.Tx, kind string) error {
	for key := range c.previous {
		if _, err := tx.ExecContext(ctx, "DELETE FROM collection_metadata WHERE kind=? AND fingerprint=?", kind, []byte(key)); err != nil {
			return err
		}
	}
	for key, data := range c.fresh {
		if _, err := tx.ExecContext(ctx, "INSERT INTO collection_metadata(kind,fingerprint,tags) VALUES(?,?,?)", kind, []byte(key), data); err != nil {
			return err
		}
	}
	return nil
}

func (c *tagCache) read(ctx context.Context, dir *os.Root, folder, name, kind, format string, info fs.FileInfo) (collectionTags, error) {
	var out collectionTags
	eligible := kind == "comics" && format == "cbz" || kind == "music" || kind == "audiobooks" || (kind == "books" && (format == "epub" || format == "fb2"))
	if c == nil || info.Size() == 0 || !eligible {
		return out, nil
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return out, errCollection
	}
	id := sha256.Sum256([]byte(fmt.Sprintf("%s/%s\x00%d:%d:%d:%d:%v", folder, name, stat.Dev, stat.Ino, info.Size(), info.ModTime().UnixNano(), stat.Ctim)))
	key := string(id[:])
	if kind == "music" {
		// Reinspect cached albums once to include MusicBrainz artist IDs.
		key = "artist-v2:" + key
	}
	if data, ok := c.previous[key]; ok {
		delete(c.previous, key)
		if json.Unmarshal(data, &out) != nil {
			return out, errPersistence
		}
		return out, nil
	}
	if c.until.IsZero() {
		c.until = time.Now().Add(4 * time.Second)
	}
	if c.remaining <= 0 || time.Now().After(c.until) {
		out.Pending = true
		return out, nil
	}
	c.remaining--
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return out, errCollection
	}
	defer f.Close()
	same := func(st fs.FileInfo, err error) bool {
		return err == nil && st.Mode().IsRegular() && os.SameFile(st, info) && st.Size() == info.Size() && st.ModTime().Equal(info.ModTime()) && st.Sys().(*syscall.Stat_t).Ctim == stat.Ctim
	}
	if !same(f.Stat()) {
		return out, errCollection
	}
	if kind == "comics" && format == "cbz" {
		out = comicTags(f, info.Size())
	} else if format == "epub" {
		out = epubTags(f, info.Size())
	} else if format == "fb2" {
		out = fb2Tags(f)
	} else {
		out = audioTags(ctx, f, kind)
	}
	if !same(f.Stat()) || !same(dir.Lstat(name)) || ctx.Err() != nil {
		return out, errCollection
	}
	if out.Pending {
		return out, nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	c.fresh[key] = data
	return out, nil
}

func tagText(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 256 || !utf8.ValidString(v) || strings.IndexFunc(v, unicode.IsControl) >= 0 {
		return ""
	}
	return v
}

func (g *collectionGroup) mergeTags(t collectionTags) {
	if g.Metadata == nil {
		g.Metadata = &contract.CollectionMetadata{}
	}
	m := g.Metadata
	if t.Pending {
		m.Pending++
		return
	}
	if t.Unreadable {
		m.Unreadable++
		return
	}
	if t.Conflict {
		g.State = "conflict"
	}
	for dst, src := range map[*string]string{
		&m.Title: t.Title, &m.Creator: t.Creator, &m.Language: t.Language, &m.Narrator: t.Narrator,
		&m.ReleaseGroup: t.ReleaseGroup, &m.Publisher: t.Publisher, &g.ProviderID: t.ProviderID,
	} {
		if src == "" {
			continue
		}
		if *dst != "" && *dst != src {
			g.State = "conflict"
			continue
		}
		*dst = src
	}
	if t.AlbumArtistID != "" {
		artists := strings.Split(t.AlbumArtistID, ";")
		if m.AlbumArtistID != "" && m.AlbumArtistID != t.AlbumArtistID || len(m.AlbumArtistIDs) > 0 && !slices.Equal(m.AlbumArtistIDs, artists) {
			g.State = "conflict"
		} else if len(artists) == 1 {
			m.AlbumArtistID = artists[0]
		} else {
			m.AlbumArtistIDs = artists
		}
	}
	if t.Codec != "" && !slices.Contains(m.Codecs, t.Codec) {
		m.Codecs = append(m.Codecs, t.Codec)
		slices.Sort(m.Codecs)
	}
	if t.Chapters > 0 {
		m.Chapters += t.Chapters
		if g.Files == 1 {
			m.ChapterTitles = t.ChapterTitles
		}
	}
}
