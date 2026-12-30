package processing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/nwaples/rardecode/v2"
)

// Retain one comparable receipt across restarts, including the exact order,
// filenames, identities and bounded samples of all client-reported parts.
func volumeReceipt(parts []Receipt) Receipt {
	sum := sha256.New()
	enc := json.NewEncoder(sum)
	for _, part := range parts {
		enc.Encode(part)
	}
	p := parts[0]
	p.VolumeCount = len(parts)
	p.VolumeDigest = hex.EncodeToString(sum.Sum(nil))
	return p
}

func (p Receipt) volumeHealth(root string, download bool) string {
	if p.VolumeCount < 2 || p.VolumeCount > medianame.MaxRARVolumes || p.VolumeDigest == "" {
		return "unavailable"
	}
	first := p
	first.VolumeCount, first.VolumeDigest = 0, ""
	status := first.health(root, download)
	if status != "verified" && status != "missing" {
		return status
	}
	parts := []Receipt{first}
	for i := 1; i < p.VolumeCount; i++ {
		name := medianame.RARVolume(first.Path, i)
		if name == "" {
			return "unavailable"
		}
		if status == "missing" {
			// A partial set cannot authorize a fresh replacement download.
			sibling := Receipt{Path: name, Device: p.Device, Inode: p.Inode}
			if sibling.health(root, download) != "missing" {
				return "changed"
			}
			continue
		}
		part, ok := downloadReceipt(root, name, 0)
		if !ok {
			return "changed"
		}
		parts = append(parts, part)
	}
	if status == "verified" && volumeReceipt(parts) != p {
		return "changed"
	}
	return status
}

// The decoder sees synthetic names only. Even an archive claiming further
// volumes cannot open an unlisted file or discover adjacent downloads.
type volumeFS struct {
	root   *os.Root
	ctx    context.Context
	files  map[string]Receipt
	opened map[string]bool
}

type volumeFile struct {
	fs.File
	ctx context.Context
}

func (v volumeFile) Read(b []byte) (int, error) {
	if err := v.ctx.Err(); err != nil {
		return 0, err
	}
	return v.File.Read(b)
}

func (v *volumeFS) Open(name string) (fs.File, error) {
	part, ok := v.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	f, err := v.root.OpenFile(part.Path, readReceiptFlags, 0)
	if err != nil {
		return nil, ErrSource
	}
	if info, err := f.Stat(); err != nil || !part.matchesOpen(f, info) {
		f.Close()
		return nil, ErrSource
	}
	v.opened[name] = true
	return volumeFile{f, v.ctx}, nil
}

func (u *unpacker) volumes(root *os.Root, sizes []int64, solid bool, password string) error {
	if len(sizes) >= medianame.MaxRARVolumes {
		return ErrArchive
	}
	parts := []Receipt{u.source}
	for i, size := range sizes {
		name := medianame.RARVolume(u.source.Path, i+1)
		if name == "" {
			return ErrArchive
		}
		part, ok := DownloadReceipt(u.downloads, name, size)
		if !ok {
			return ErrSource
		}
		parts = append(parts, part)
	}
	u.source = volumeReceipt(parts)
	v := &volumeFS{root: root, ctx: u.ctx, files: map[string]Receipt{}, opened: map[string]bool{}}
	for i, part := range parts {
		v.files[medianame.RARVolume("cask.rar", i)] = part
	}
	opts := append(rarOptions(password), rardecode.FileSystem(v))
	r, err := rardecode.OpenReader("cask.rar", opts...)
	if err != nil {
		return rarError(err)
	}
	defer r.Close()
	if err := u.readRAR(&r.Reader, solid, password != ""); err != nil {
		return err
	}
	if len(v.opened) != len(parts) {
		return ErrArchive
	}
	return nil
}
