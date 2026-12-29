package processing

import (
	"os"
	"path/filepath"
)

// DownloadReceipt binds a review to a client-reported regular file inside
// the downloads mount. Use the same bounded fingerprint as the importer.
func DownloadReceipt(downloads, relative string, size int64) (Receipt, bool) {
	if size <= 0 {
		return Receipt{}, false
	}
	return downloadReceipt(downloads, relative, size)
}

// A zero expected size is only for rechecking an existing volume set against
// its persisted fingerprint. Initial imports always require client sizes.
func downloadReceipt(downloads, relative string, size int64) (Receipt, bool) {
	if !filepath.IsLocal(relative) {
		return Receipt{}, false
	}
	root, err := os.OpenRoot(downloads)
	if err != nil {
		return Receipt{}, false
	}
	defer root.Close()
	for parent := filepath.Dir(relative); parent != "."; parent = filepath.Dir(parent) {
		st, err := root.Lstat(parent)
		if err != nil || !st.IsDir() {
			return Receipt{}, false
		}
	}
	st, err := root.Lstat(relative)
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || size != 0 && st.Size() != size {
		return Receipt{}, false
	}
	size = st.Size()
	f, err := root.OpenFile(relative, readReceiptFlags, 0)
	if err != nil {
		return Receipt{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(st, info) || info.Size() != size {
		return Receipt{}, false
	}
	p := receipt(relative, info)
	p.Sample, err = sampleFile(f, size)
	if err != nil || p.Sample == "" {
		return Receipt{}, false
	}
	return p, true
}
