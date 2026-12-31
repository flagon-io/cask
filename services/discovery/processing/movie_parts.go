package processing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
)

// DiscSuffix keeps reviewed, staged and restored filenames identical.
func DiscSuffix(number, total int) string { return fmt.Sprintf(" - Disc %d of %d", number, total) }

// DiscName leaves the canonical edition tag last so the catalog and
// external players recognize the cut on every part.
func (m Movie) DiscName(stem, suffix string) string {
	if m.MovieEdition == "" {
		return stem + suffix
	}
	tag := " {edition-" + medianame.EditionLabel(m.MovieEdition) + "}"
	return strings.TrimSuffix(stem, tag) + suffix + tag
}

func (m Movie) setConversion() string {
	if !m.Transcode {
		return ""
	}
	if m.ReuseStreams {
		return "selective"
	}
	return "transcode"
}

// A limit belongs to the whole movie. During repair only surviving discs
// count towards it. Never pass zero remaining bytes as an unlimited budget.
func (m Movie) forDisc(number, total int, others []Receipt) (Movie, error) {
	if !m.Transcode {
		return m, nil
	}
	if m.MaxOutputBytes > 0 {
		for _, file := range others {
			if file.Size <= 0 || uint64(file.Size) >= m.MaxOutputBytes {
				return Movie{}, ErrOutputLimit
			}
			m.MaxOutputBytes -= uint64(file.Size)
		}
	}
	if report := m.Report; report != nil {
		m.Report = func(p Progress) { p.Disc, p.Discs = number, total; report(p) }
		m.Report(Progress{})
	}
	return m, nil
}

// ImportMovieParts creates a new movie directory in one no-replace rename.
// Keep the staging directory hidden from Catalog. Never merge a set into an
// existing title or remove unrecognized files if staging is interrupted.
func ImportMovieParts(ctx context.Context, downloads, library string, m Movie, parts []Receipt) error {
	if len(parts) < 2 || len(parts) > 12 || m.BeforePublish == nil || m.VerifiedQuality == "" ||
		m.Archive != nil || m.Restore != nil || m.Previous != nil || m.StageID != "" ||
		m.LinkedMovie || m.AssignedEdition || m.Episode != 0 || m.Season != 0 {
		return ErrSource
	}
	dir, _, err := m.destination()
	if err != nil {
		return err
	}
	top, final := filepath.Dir(dir), filepath.Base(dir)
	root, err := os.OpenRoot(library)
	if err != nil {
		return ErrOutput
	}
	defer root.Close()
	mode := os.FileMode(0755)
	if m.Shared {
		mode = 0775
	}
	if err := root.Mkdir(top, mode); err != nil && !os.IsExist(err) {
		return ErrOutput
	}
	info, err := root.Lstat(top)
	if err != nil || !info.IsDir() {
		return ErrOutput
	}
	parent, err := root.OpenRoot(top)
	if err != nil {
		return ErrOutput
	}
	defer parent.Close()
	if _, err := parent.Lstat(final); !os.IsNotExist(err) {
		return ErrExists
	}
	id, err := ident.NewV7()
	if err != nil {
		return ErrOutput
	}
	temp := ".cask-" + id + ".partial"
	if err := parent.Mkdir(temp, mode); err != nil {
		return ErrOutput
	}
	stage, err := parent.OpenRoot(temp)
	if err != nil {
		return ErrOutput
	}
	defer stage.Close()
	pinned, err := stage.Stat(".")
	if err != nil {
		return ErrOutput
	}
	current := func() bool {
		p, err := root.Lstat(top)
		d, e := parent.Lstat(temp)
		return err == nil && e == nil && os.SameFile(p, info) && os.SameFile(d, pinned)
	}
	var staged []Receipt
	published := false
	defer func() {
		if published {
			return
		}
		for _, f := range staged {
			name := filepath.Base(f.Path)
			if f.matches(stage, name) {
				_ = stage.Remove(name)
			}
		}
		if current() {
			_ = parent.Remove(temp)
		}
	}()
	check := m.BeforePublish
	m.BeforePublish = nil
	seen := map[[2]uint64]bool{}
	for i, part := range parts {
		inode := [2]uint64{part.Device, part.Inode}
		if seen[inode] || part.Inode == 0 || part.Sample == "" || !current() {
			return ErrChanged
		}
		seen[inode] = true
		disc, err := m.forDisc(i+1, len(parts), staged)
		if err != nil {
			return err
		}
		var output Receipt
		disc.Receipt, disc.ReviewedSource, disc.Path, disc.Size = &output, &part, part.Path, part.Size
		suffix := DiscSuffix(i+1, len(parts))
		if err := importVideo(ctx, downloads, library, disc, filepath.Join(top, temp), suffix); err != nil {
			return err
		}
		staged = append(staged, output)
	}
	if ctx.Err() != nil || !check() {
		return ErrChanged
	}
	for i, f := range staged {
		fresh, ok := DownloadReceipt(downloads, parts[i].Path, parts[i].Size)
		if !ok || fresh != parts[i] || !f.matches(stage, filepath.Base(f.Path)) {
			return ErrChanged
		}
	}
	folder, err := stage.Open(".")
	if err != nil {
		return ErrOutput
	}
	defer folder.Close()
	names, err := folder.Readdirnames(len(parts) + 1)
	if err != nil || len(names) != len(parts) || !current() || ctx.Err() != nil {
		return ErrChanged
	}
	if folder.Sync() != nil {
		return ErrOutput
	}
	if err := moveNew(parent, temp, final); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrExists
		}
		return ErrOutput
	}
	published = true
	if m.Set != nil {
		for i := range staged {
			staged[i].Path = filepath.Join(dir, filepath.Base(staged[i].Path))
		}
		_, inode := identity(pinned)
		*m.Set = MovieSet{SourceKey: movieSourcesKey(parts), Folder: inode, Files: staged, Shared: m.Shared, Conversion: m.setConversion()}
	}
	return nil
}

// Two downloads can have the same size and sample, especially when copied.
// Bind their original paths and identities to their disc numbers as well.
func movieSourcesKey(parts []Receipt) string {
	data, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

type MovieSet struct {
	Conversion string    `json:"conversion,omitempty"`
	SourceKey  string    `json:"source_key"`
	Folder     uint64    `json:"folder_inode"`
	Files      []Receipt `json:"files"`
	Shared     bool      `json:"shared"`
}

func (set MovieSet) Valid(parts []Receipt) bool {
	if set.Conversion != "" && set.Conversion != "selective" && set.Conversion != "transcode" {
		return false
	}
	if len(set.Files) < 2 || len(set.Files) > 12 || len(parts) != len(set.Files) || set.Folder == 0 || set.SourceKey != movieSourcesKey(parts) {
		return false
	}
	for i, f := range set.Files {
		src := parts[i]
		if !filepath.IsLocal(f.Path) || filepath.Clean(f.Path) != f.Path || f.Inode == 0 || f.Size <= 0 || f.Sample == "" ||
			f.Device != set.Files[0].Device || filepath.Dir(f.Path) != filepath.Dir(set.Files[0].Path) {
			return false
		}
		if set.Conversion != "" {
			if filepath.Ext(f.Path) != ".mkv" || slices.ContainsFunc(parts, func(p Receipt) bool { return p.Device == f.Device && p.Inode == f.Inode }) {
				return false
			}
		} else if f.Size != src.Size || f.Sample != src.Sample || set.Shared && (f.Device != src.Device || f.Inode != src.Inode || f.Modified != src.Modified) {
			return false
		}
		for _, prev := range set.Files[:i] {
			if prev.Inode == f.Inode || prev.Path == f.Path {
				return false
			}
		}
	}
	return true
}

// Survivors returns only the verified members of the original folder.
// Unrecognized videos, subdirectories and symlinks require manual review.
func (set MovieSet) Survivors(library string) ([]Receipt, bool) {
	if len(set.Files) < 2 || set.Folder == 0 {
		return nil, false
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, false
	}
	defer root.Close()
	dir := filepath.Dir(set.Files[0].Path)
	folder, err := root.Open(dir)
	if err != nil {
		return nil, false
	}
	defer folder.Close()
	info, err := folder.Stat()
	if err != nil || !info.IsDir() {
		return nil, false
	}
	dev, ino := identity(info)
	if dev != set.Files[0].Device || ino != set.Folder {
		return nil, false
	}
	var present []Receipt
	known := map[string]bool{}
	for _, f := range set.Files {
		switch f.Health(library) {
		case "verified":
			present = append(present, f)
			known[filepath.Base(f.Path)] = true
		case "missing":
		default:
			return nil, false
		}
	}
	entries, err := folder.ReadDir(513)
	if err != nil && err != io.EOF || len(entries) > 512 {
		return nil, false
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			return nil, false
		}
		if known[name] {
			delete(known, name)
			continue
		}
		switch strings.ToLower(filepath.Ext(name)) {
		case ".srt", ".vtt", ".sub", ".idx", ".ass", ".ssa", ".nfo", ".jpg", ".png", ".webp":
		case ".partial":
			if !strings.HasPrefix(name, ".cask-") {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return present, len(known) == 0
}

func (set MovieSet) Restore(ctx context.Context, downloads, library string, m Movie, parts []Receipt, number int) (MovieSet, error) {
	if !set.Valid(parts) || number < 1 || number > len(parts) || m.Shared != set.Shared || m.BeforePublish == nil ||
		m.VerifiedQuality == "" || m.setConversion() != set.Conversion || m.Previous != nil || m.Restore != nil || m.StageID != "" || m.Archive != nil ||
		m.LinkedMovie || m.AssignedEdition || m.Episode != 0 || m.Season != 0 {
		return set, ErrSource
	}
	dir, name, err := m.destination()
	if err != nil {
		return set, err
	}
	for i, src := range parts {
		ext := strings.ToLower(filepath.Ext(src.Path))
		if !VideoExtension(ext) {
			return set, ErrSource
		}
		if m.Transcode {
			ext = ".mkv"
		}
		if set.Files[i].Path != filepath.Join(dir, m.DiscName(name, DiscSuffix(i+1, len(parts)))+ext) {
			return set, ErrChanged
		}
	}
	prior, ok := set.Survivors(library)
	missing, src := set.Files[number-1], parts[number-1]
	if !ok || missing.Health(library) != "missing" {
		return set, ErrChanged
	}
	check := m.BeforePublish
	m.BeforePublish = func() bool {
		if !check() {
			return false
		}
		current, ok := set.Survivors(library)
		return ok && slices.Equal(current, prior)
	}
	m, err = m.forDisc(number, len(parts), prior)
	if err != nil {
		return set, err
	}
	var result Receipt
	folder := set.Folder
	m.MovieFolderInode = &folder
	m.Path, m.Size, m.ReviewedSource, m.Receipt = src.Path, src.Size, &src, &result
	if !m.Shared && !m.Transcode {
		m.copyModified = &missing.Modified
	}
	if err := importVideo(ctx, downloads, library, m, dir, DiscSuffix(number, len(parts))); err != nil {
		return set, err
	}
	set.Files = slices.Clone(set.Files)
	set.Files[number-1] = result
	return set, nil
}
