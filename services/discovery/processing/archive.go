package processing

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/nwaples/rardecode/v2"
)

var (
	ErrArchive      = errors.New("invalid or unsupported archive")
	ErrArchiveMatch = errors.New("expected one matching archived video")
	ErrArchiveLimit = errors.New("archived video exceeds limit")
)

// ArchiveVideo owns a single private staging file. Member names are metadata
// only. No directory or filename from inside an archive reaches the filesystem.
type ArchiveVideo struct {
	Member         string
	source, staged Receipt
	downloads      string
	root           *os.Root
	file           *os.File
}

func (a *ArchiveVideo) Close() {
	if a.file != nil {
		st, err := a.file.Stat()
		current, e := a.root.Lstat(a.staged.Path)
		a.file.Close()
		if err == nil && e == nil && os.SameFile(st, current) {
			a.root.Remove(a.staged.Path)
		}
	}
	a.root.Close()
}

func (a *ArchiveVideo) current() bool {
	if a == nil {
		return true
	}
	if a.source.VolumeCount > 0 {
		return a.source.DownloadHealth(a.downloads) == "verified"
	}
	got, ok := DownloadReceipt(a.downloads, a.source.Path, a.source.Size)
	return ok && got == a.source
}

type unpacker struct {
	*ArchiveVideo
	ctx     context.Context
	matches func(string) bool
	limit   int64
	reserve uint64
}

// Unpack reads a single completed download. Only the selected member is
// inflated. Its original archive receipt remains the durable restore source.
func Unpack(ctx context.Context, downloads, library, relative string, size int64, partSizes []int64, limitGiB int, reserve uint64, matches func(string) bool) (*ArchiveVideo, error) {
	if limitGiB < 1 || limitGiB > 128 || matches == nil {
		return nil, ErrArchiveLimit
	}
	source, ok := DownloadReceipt(downloads, relative, size)
	if !ok {
		return nil, ErrSource
	}
	src, err := os.OpenRoot(downloads)
	if err != nil {
		return nil, ErrSource
	}
	defer src.Close()
	f, err := src.OpenFile(relative, readReceiptFlags, 0)
	if err != nil {
		return nil, ErrSource
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !source.matchesOpen(f, st) {
		return nil, ErrSource
	}
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, ErrOutput
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	a := &ArchiveVideo{source: source, downloads: downloads, root: root}
	u := unpacker{a, ctx, matches, int64(limitGiB) << 30, reserve}
	if len(partSizes) > 0 {
		err = u.volumes(src, partSizes)
	} else {
		switch strings.ToLower(path.Ext(relative)) {
		case ".zip":
			err = u.zip(f)
		case ".rar":
			err = u.rar(f)
		default:
			err = ErrArchive
		}
	}
	if err == nil && a.file == nil {
		err = ErrArchiveMatch
	}
	if err == nil && (!a.current() || ctx.Err() != nil) {
		err = ErrSource
	}
	if err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

func (u *unpacker) selectVideo(name string, mode fs.FileMode, size int64) (bool, error) {
	if mode.IsDir() {
		name = strings.TrimSuffix(name, "/")
	}
	if !fs.ValidPath(name) || name == "." || len(name) > 4096 || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 || !mode.IsRegular() && mode.Type() != fs.ModeDir {
		return false, ErrArchive
	}
	if mode.IsDir() {
		return false, nil
	}
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".zip", ".rar", ".7z", ".tar", ".gz":
		return false, ErrArchive
	}
	if !VideoExtension(ext) || medianame.AncillaryVideo(name) || !u.matches(name) {
		return false, nil
	}
	if u.Member != "" || size <= 0 {
		return false, ErrArchiveMatch
	}
	if size > u.limit {
		return false, ErrArchiveLimit
	}
	u.Member = name
	return true, nil
}

func (u *unpacker) extract(r io.Reader, size int64) error {
	id, err := ident.NewV7()
	if err != nil {
		return ErrOutput
	}
	name := ".cask-" + id + ".partial"
	u.file, err = u.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return ErrOutput
	}
	u.staged.Path = name
	for left := size; left > 0; {
		if u.ctx.Err() != nil {
			return ErrArchive
		}
		free := freeBytes(u.root)
		if free == nil && u.reserve != 0 || free != nil && (*free < u.reserve || *free-u.reserve < uint64(left)) {
			return ErrSpace
		}
		chunk := min(left, 64<<20)
		n, err := io.Copy(u.file, io.LimitReader(r, chunk))
		if errors.Is(err, syscall.ENOSPC) {
			return ErrSpace
		}
		if err != nil || n != chunk {
			return ErrArchive
		}
		left -= n
	}
	// Force checksum readers to finish, and reject undeclared trailing data.
	if n, err := r.Read(make([]byte, 1)); n != 0 || err != io.EOF {
		return ErrArchive
	}
	if u.file.Sync() != nil {
		return ErrOutput
	}
	st, err := u.file.Stat()
	if err != nil || st.Size() != size {
		return ErrOutput
	}
	u.staged = receipt(name, st)
	u.staged.Sample, err = sampleFile(u.file, size)
	if err != nil {
		return ErrOutput
	}
	return nil
}

const archiveEntries = 4096

// Bound the work archive/zip can do before it returns a file list. ZIP64
// end records also carry a uint64 entry count used for slice preallocation.
type zipIndex struct {
	*os.File
	budget int
}

func (z *zipIndex) ReadAt(p []byte, off int64) (int, error) {
	if z.budget < 0 {
		return z.File.ReadAt(p, off)
	}
	if len(p) > z.budget {
		return 0, ErrArchive
	}
	z.budget -= len(p)
	n, err := z.File.ReadAt(p, off)
	if n == 56 && string(p[:4]) == "PK\x06\x06" && binary.LittleEndian.Uint64(p[32:]) > archiveEntries {
		return 0, ErrArchive
	}
	return n, err
}

func (u *unpacker) zip(f *os.File) error {
	index := &zipIndex{f, 2 << 20}
	zr, err := zip.NewReader(index, u.source.Size)
	if err != nil || len(zr.File) > archiveEntries {
		return ErrArchive
	}
	index.budget = -1
	var video *zip.File
	for _, entry := range zr.File {
		if entry.Flags&1 != 0 || entry.UncompressedSize64 > 1<<62 {
			return ErrArchive
		}
		selected, err := u.selectVideo(entry.Name, entry.Mode(), int64(entry.UncompressedSize64))
		if err != nil {
			return err
		}
		if selected {
			video = entry
		}
	}
	if video == nil {
		return ErrArchiveMatch
	}
	r, err := video.Open()
	if err != nil {
		return ErrArchive
	}
	defer r.Close()
	return u.extract(r, int64(video.UncompressedSize64))
}

type archiveReader struct {
	ctx context.Context
	r   io.Reader
}

func (r archiveReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (u *unpacker) rar(f *os.File) error {
	// Never let the decoder look up adjacent volumes on the host.
	r, err := rardecode.NewReader(archiveReader{u.ctx, f}, rardecode.MaxDictionarySize(64<<20))
	if err != nil {
		return ErrArchive
	}
	return u.readRAR(r)
}
func (u *unpacker) readRAR(r *rardecode.Reader) error {
	for i := 0; ; i++ {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil || i >= archiveEntries || h.Encrypted || h.HeaderEncrypted || h.Solid || h.LinkType != 0 || h.UnKnownSize {
			return ErrArchive
		}
		selected, err := u.selectVideo(h.Name, h.Mode(), h.UnPackedSize)
		if err != nil {
			return err
		}
		if selected {
			if err := u.extract(r, h.UnPackedSize); err != nil {
				return err
			}
		}
	}
}
