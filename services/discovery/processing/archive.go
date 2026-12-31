package processing

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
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
	ErrArchivePassword = errors.New("missing or incorrect archive password")
	ErrArchive         = errors.New("invalid or unsupported archive")
	ErrArchiveMatch    = errors.New("expected one matching archived video")
	ErrArchiveLimit    = errors.New("archived video exceeds limit")
	ErrSolidLimit      = errors.New("solid RAR exceeds decode limit")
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
// staged. Solid RAR members share a dictionary and must be decoded in order.
// The original archive receipt remains the durable restore source.
func Unpack(ctx context.Context, downloads, library, relative string, size int64, partSizes []int64, limitGiB int, reserve uint64, matches func(string) bool) (*ArchiveVideo, error) {
	return UnpackWithPassword(ctx, downloads, library, relative, size, partSizes, limitGiB, reserve, "", matches)
}

// UnpackWithPassword uses one transfer-specific password for RAR and ZIP files.
// Keep it out of the staged video, source receipt, diagnostics and callbacks.
func UnpackWithPassword(ctx context.Context, downloads, library, relative string, size int64, partSizes []int64, limitGiB int, reserve uint64, password string, matches func(string) bool) (*ArchiveVideo, error) {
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
		err = u.volumes(src, partSizes, solidRAR(f), password)
	} else {
		switch strings.ToLower(path.Ext(relative)) {
		case ".zip":
			err = u.zip(f, password)
		case ".rar":
			err = u.rar(f, password)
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

func (u *unpacker) zip(f *os.File, password string) error {
	index := &zipIndex{f, 2 << 20}
	zr, err := zip.NewReader(index, u.source.Size)
	if errors.Is(err, zip.ErrFormat) {
		zr, err = recoverZIPFooter(f, u.source.Size)
	}
	if err != nil || len(zr.File) > archiveEntries {
		return ErrArchive
	}
	index.budget = -1
	var video *zip.File
	for _, entry := range zr.File {
		if entry.Flags&0x2040 != 0 || entry.UncompressedSize64 > 1<<62 {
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
	if video.Flags&1 != 0 {
		if password == "" {
			return ErrArchivePassword
		}
		return u.encryptedZIP(f, video, password)
	}
	r, err := video.Open()
	if err != nil {
		return ErrArchive
	}
	defer r.Close()
	return u.extract(r, int64(video.UncompressedSize64))
}

// Keep the same pinned archive descriptor and bounded staging path as plain
// ZIPs. Only the selected member is streamed. The password travels on stdin,
// never through arguments, environment, filenames or captured diagnostics.
func (u *unpacker) encryptedZIP(f *os.File, video *zip.File, password string) error {
	if strings.HasPrefix(video.Name, "@") || strings.HasPrefix(video.Name, "-") ||
		len(password) > 128 || strings.ContainsAny(password, "\r\n\x00") {
		return ErrArchive
	}
	ctx, cancel := context.WithCancel(u.ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "7zz", "x", "-tzip", "-so", "-spd", "-ssc", "-r-", "-mmt=1", "--", "/proc/self/fd/3", video.Name)
	cmd.ExtraFiles = []*os.File{f}
	cmd.Stdin = strings.NewReader(password + "\n")
	cmd.Env = []string{"LANG=C.UTF-8"}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return ErrArchive
	}
	defer pipe.Close()
	if cmd.Start() != nil {
		return ErrArchive
	}
	staged := u.extract(pipe, int64(video.UncompressedSize64))
	if staged != nil {
		cancel()
	}
	// Integrity errors can be reported only after the last byte is read.
	// Wait for the decoder before allowing a verified video to be published.
	result := cmd.Wait()
	if staged != nil && staged != ErrArchive {
		return staged
	}
	if u.ctx.Err() != nil {
		return ErrSource
	}
	if result != nil {
		return ErrArchivePassword
	}
	return staged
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

func rarOptions(password string) []rardecode.Option {
	opts := []rardecode.Option{rardecode.MaxDictionarySize(64 << 20)}
	if password != "" {
		opts = append(opts, rardecode.Password(password))
	}
	return opts
}

func rarError(err error) error {
	if errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrArchivedFileEncrypted) || errors.Is(err, rardecode.ErrBadPassword) {
		return ErrArchivePassword
	}
	return ErrArchive
}

func (u *unpacker) rar(f *os.File, password string) error {
	// Never let the decoder look up adjacent volumes on the host.
	r, err := rardecode.NewReader(archiveReader{u.ctx, f}, rarOptions(password)...)
	if err != nil {
		return rarError(err)
	}
	return u.readRAR(r, solidRAR(f), password != "")
}

// The first member does not carry the solid bit. Reader.Next implicitly
// decompresses it when the archive is solid, bypassing the per-entry checksum
// reader. Read the main header before deciding whether skipping is cheap.
// Unknown layouts take the bounded streaming path. rardecode still validates
// the headers and checksums and handles all actual decoding.
func solidRAR(f io.ReaderAt) bool {
	var header [96]byte
	n, _ := f.ReadAt(header[:], 0)
	b := header[:n]
	if bytes.HasPrefix(b, []byte("Rar!\x1a\x07\x00")) && n >= 12 && b[9] == 0x73 {
		return binary.LittleEndian.Uint16(b[10:])&8 != 0
	}
	if !bytes.HasPrefix(b, []byte("Rar!\x1a\x07\x01\x00")) || n <= 12 {
		return true
	}
	r := bytes.NewReader(b[12:])                     // signature and header CRC
	if _, err := binary.ReadUvarint(r); err != nil { // header length
		return true
	}
	if kind, err := binary.ReadUvarint(r); err != nil || kind != 1 {
		return true
	}
	flags, err := binary.ReadUvarint(r)
	if err != nil {
		return true
	}
	for _, field := range []uint64{1, 2} { // optional extra and data lengths
		if flags&field != 0 {
			if _, err := binary.ReadUvarint(r); err != nil {
				return true
			}
		}
	}
	arc, err := binary.ReadUvarint(r)
	return err != nil || arc&4 != 0
}

func (u *unpacker) readRAR(r *rardecode.Reader, solid, hasPassword bool) error {
	remaining := int64(128) << 30
	for i := 0; ; i++ {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return rarError(err)
		}
		if (h.Encrypted || h.HeaderEncrypted) && !hasPassword {
			return ErrArchivePassword
		}
		if i >= archiveEntries || h.LinkType != 0 || h.UnKnownSize || h.UnPackedSize < 0 || h.Solid && !solid {
			return ErrArchive
		}
		selected, err := u.selectVideo(h.Name, h.Mode(), h.UnPackedSize)
		if err != nil {
			return err
		}
		if solid {
			if h.UnPackedSize > remaining {
				return ErrSolidLimit
			}
			remaining -= h.UnPackedSize
			if !selected {
				// Keep the dictionary and verify even skipped members. Never
				// materialize a preceding episode, sample or unrelated file.
				n, err := io.Copy(io.Discard, io.LimitReader(archiveReader{u.ctx, r}, h.UnPackedSize+1))
				if err != nil || n != h.UnPackedSize {
					return ErrArchive
				}
			}
		}
		if selected {
			if err := u.extract(r, h.UnPackedSize); err != nil {
				return err
			}
		}
	}
}
