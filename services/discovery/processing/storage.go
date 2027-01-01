package processing

import (
	"os"
	"path/filepath"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func probeRoot(path string) *os.Root {
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() {
		return nil
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil
	}
	dir, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil
	}
	dir.Close()
	return root
}

// Only use exclusive, randomly named files in configured roots. Read-only
// download mounts in copy mode must never see a write.
func CheckStorage(downloads, library string, shared bool) (result contract.StorageCheck) {
	result.Cleanup = true
	result.Configured = true
	result.Shared = shared
	src := probeRoot(downloads)
	if src != nil {
		defer src.Close()
		result.Downloads = true
		result.DownloadFreeBytes = freeBytes(src)
		result.DownloadTotalBytes = totalBytes(src)
	}
	dst := probeRoot(library)
	if dst == nil {
		return
	}
	defer dst.Close()
	result.Library = true
	result.FreeBytes = freeBytes(dst)
	result.TotalBytes = totalBytes(dst)
	if src != nil {
		a, errA := src.Stat(".")
		b, errB := dst.Stat(".")
		if errA == nil && errB == nil {
			devA, inoA := identity(a)
			devB, inoB := identity(b)
			if inoA != 0 && inoB != 0 {
				same := devA == devB
				result.SameFilesystem = &same
			}
		}
	}
	probeWrites(src, dst, &result)
	return
}

// CanUpgrade probes beside the installed file because a title folder may
// live on a different filesystem from the library root. Never use the
// installed file itself as one of the exchange operands.
func (p Receipt) CanUpgrade(library string) bool {
	if p.Health(library) != "verified" {
		return false
	}
	root := probeRoot(library)
	if root == nil {
		return false
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(p.Path))
	if err != nil {
		return false
	}
	defer dir.Close()
	if !p.matches(dir, filepath.Base(p.Path)) {
		return false
	}
	report := contract.StorageCheck{Cleanup: true}
	probeWrites(nil, dir, &report)
	return report.Exchange && report.Cleanup && p.Health(library) == "verified"
}

func probeWrites(src, dst *os.Root, result *contract.StorageCheck) {
	id, err := ident.NewV7()
	if err != nil {
		return
	}
	prefix := ".cask-check-" + id
	// Store file identities to verify every probe name at cleanup, even
	// after a successful exchange. Never remove a foreign replacement.
	type probe struct {
		root *os.Root
		name string
		info os.FileInfo
	}
	var files []probe
	defer func() {
		for _, f := range files {
			current, err := f.root.Lstat(f.name)
			if err != nil || f.info == nil || !os.SameFile(f.info, current) || f.root.Remove(f.name) != nil {
				result.Cleanup = false
			}
		}
	}()
	create := func(root *os.Root, name string) *os.File {
		file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil
		}
		info, err := file.Stat()
		files = append(files, probe{root, name, info})
		if err != nil {
			file.Close()
			return nil
		}
		if _, err = file.Write([]byte("cask")); err != nil || file.Sync() != nil {
			file.Close()
			return nil
		}
		return file
	}
	a, b := prefix+"-a", prefix+"-b"
	first := create(dst, a)
	if first == nil {
		return
	}
	defer first.Close()
	result.Writable = true
	second := create(dst, b)
	if second == nil {
		return
	}
	defer second.Close()
	if exchange(dst, a, b) == nil {
		files[0].info, files[1].info = files[1].info, files[0].info
		x, e1 := dst.Lstat(a)
		y, e2 := dst.Lstat(b)
		result.Exchange = e1 == nil && e2 == nil && os.SameFile(x, files[0].info) && os.SameFile(y, files[1].info)
	}
	if result.Shared && src != nil {
		source := create(src, prefix+"-src")
		if source == nil {
			return
		}
		defer source.Close()
		name := prefix + "-link"
		if hardlink(source, dst, name) == nil {
			info := files[len(files)-1].info
			files = append(files, probe{dst, name, info})
			linked, e := dst.Lstat(name)
			result.Hardlink = e == nil && os.SameFile(info, linked)
		}
	}
	return
}

// Check both roots again at submission time. A share disappearing after
// search must not be treated as an empty, healthy library.
func RootsAvailable(downloads, library string) bool {
	for _, path := range []string{downloads, library} {
		r := probeRoot(path)
		if r == nil {
			return false
		}
		r.Close()
	}
	return true
}

type Volume struct {
	Total  uint64
	Device uint64
	Free   uint64
}

// Observe available (non-reserved) blocks and filesystem identity through
// the same pinned root, even when download and media paths are bind mounts.
func Capacity(path string) (Volume, bool) {
	root := probeRoot(path)
	if root == nil {
		return Volume{}, false
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return Volume{}, false
	}
	device, inode := identity(info)
	free := freeBytes(root)
	if inode == 0 || free == nil {
		return Volume{}, false
	}
	return Volume{Device: device, Free: *free, Total: totalBytes(root)}, true
}
