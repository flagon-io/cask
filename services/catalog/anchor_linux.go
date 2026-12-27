package catalog

import (
	"fmt"
	"os"
	"syscall"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func seriesAnchor(info os.FileInfo, id string) string {
	return matchDigest(id, fmt.Sprint(info.Sys().(*syscall.Stat_t).Ino))
}

func movieKey(path string, info os.FileInfo) string {
	st := info.Sys().(*syscall.Stat_t)
	return contract.MovieFileKey(path, uint64(st.Dev), st.Ino, info.Size(), info.ModTime().UnixNano())
}
