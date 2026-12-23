package processing

import (
	"os"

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
	}
	dst := probeRoot(library)
	if dst == nil {
		return
	}
	defer dst.Close()
	result.Library = true
	result.FreeBytes = freeBytes(dst)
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
	if shared && src != nil {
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
	return Volume{device, *free}, true
}
