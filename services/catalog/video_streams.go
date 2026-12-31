package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const indexedStreams = " FROM files LEFT JOIN video_streams ON file=path AND fingerprint=signature"

func indexSignature(path string, info os.FileInfo) string {
	if key := movieKey(path, info); key != "" {
		return key
	}
	return fmt.Sprintf("%d/%d", info.ModTime().UnixNano(), info.Size())
}

// An index entry never supplies a command argument. Pin the current file
// under the media root, then verify its identity again after FFprobe exits.
func inspectIndexFile(ctx context.Context, root *os.Root, name, key string) (contract.VideoStreams, bool) {
	var out contract.VideoStreams
	path := filepath.FromSlash(name)
	if !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return out, false
	}
	matches := func(info os.FileInfo, err error) bool {
		return err == nil && info.Mode().IsRegular() && indexSignature(path, info) == key
	}
	dir := "."
	for _, part := range strings.Split(filepath.Dir(path), string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return out, false
		}
	}
	if !matches(root.Lstat(path)) {
		return out, false
	}
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return out, false
	}
	defer f.Close()
	if !matches(f.Stat()) {
		return out, false
	}
	out = inspectTracks(ctx, f)
	out.Checked = time.Now().UTC().Format(time.RFC3339Nano)
	return out, ctx.Err() == nil && matches(f.Stat()) && matches(root.Lstat(path))
}

func inspectTracks(ctx context.Context, f *os.File) contract.VideoStreams {
	unknown := contract.VideoStreams{State: "unknown"}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	select {
	case probeSlots <- struct{}{}:
		defer func() { <-probeSlots }()
	case <-ctx.Done():
		return unknown
	}
	data, err := mediaOutput(ctx, f, 256<<10, "ffprobe", "-show_entries", "stream=codec_type,codec_name,width,height,channels:stream_disposition=attached_pic,comment:stream_tags=title,handler_name", "-of", "json", "/proc/self/fd/3")
	var raw struct {
		Streams []struct {
			Type                    string `json:"codec_type"`
			Codec                   string `json:"codec_name"`
			Width, Height, Channels int
			Disposition             struct {
				Cover   int `json:"attached_pic"`
				Comment int
			}
			Tags struct {
				Title   string
				Handler string `json:"handler_name"`
			}
		}
	}
	if err != nil || json.Unmarshal(data, &raw) != nil {
		return unknown
	}
	out := contract.VideoStreams{State: "no_audio"}
	for _, t := range raw.Streams {
		valid := t.Codec != "" && t.Codec != "unknown"
		switch t.Type {
		case "video":
			if valid && t.Disposition.Cover == 0 && out.Video == "" && t.Width > 0 && t.Height > 0 {
				out.Video, out.Width, out.Height = t.Codec, t.Width, t.Height
			}
		case "audio":
			out.AudioTracks++
			if valid && out.Audio == "" && t.Channels > 0 && t.Disposition.Comment == 0 && !medianame.Commentary(t.Tags.Title, t.Tags.Handler) {
				out.Audio, out.State = t.Codec, "ok"
			}
		case "subtitle":
			out.Subtitles++
		}
	}
	if out.Video == "" {
		return unknown
	}
	return out
}

func (s *Service) inspectIndexBatch(ctx context.Context, db *sql.DB, background bool) error {
	var revision int
	var enabled, failed bool
	var cadence, scanned string
	if err := db.QueryRowContext(ctx, "SELECT revision,cadence,scanned,failed,enabled FROM settings JOIN stream_settings USING(id) WHERE id=1").Scan(&revision, &cadence, &scanned, &failed, &enabled); err != nil {
		return err
	}
	if scanned == "" || failed || background && (!enabled || cadence == "manual") {
		return nil
	}
	budget := 9 * time.Second
	cutoff := time.Now().UTC()
	if background {
		cutoff = cutoff.Add(-24 * time.Hour)
		if cadence != "watch" {
			budget = 45 * time.Second
		}
	}
	probe, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// Release SQLite before starting external processes. The conditional write
	// below discards results from obsolete inventories and cancelled schedules.
	rows, err := db.QueryContext(ctx, "SELECT path,signature"+indexedStreams+` WHERE change<>'missing' AND (checked IS NULL OR checked<?)
 ORDER BY checked,path LIMIT 500`, cutoff.Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	type target struct{ name, key string }
	var pending []target
	for rows.Next() {
		var t target
		if err := rows.Scan(&t.name, &t.key); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, t)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	root, err := os.OpenRoot(s.library)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, t := range pending {
		result, ok := inspectIndexFile(probe, root, t.name, t.key)
		if probe.Err() != nil {
			break
		}
		if !ok {
			// Move stale paths out of the unchecked queue so a disconnected
			// directory cannot starve the rest of the library.
			result = contract.VideoStreams{State: "rescan", Checked: time.Now().UTC().Format(time.RFC3339Nano)}
		}
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		saved, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO video_streams(file,fingerprint,state,checked,result)
   SELECT path,signature,?,?,? FROM files,settings WHERE path=? AND signature=? AND change<>'missing' AND revision=? AND failed=0`, result.State, result.Checked, string(data), t.name, t.key, revision)
		if err != nil {
			return err
		}
		if n, err := saved.RowsAffected(); err != nil || n == 0 {
			return err
		}
	}
	return ctx.Err()
}

func (s *Service) scheduledStreams(ctx context.Context) error {
	if !s.videoStreamsMu.TryLock() {
		return nil
	}
	defer s.videoStreamsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := s.openVideoIndex(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return s.inspectIndexBatch(ctx, db, true)
}
