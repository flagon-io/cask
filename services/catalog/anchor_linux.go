package catalog

import (
	"fmt"
	"os"
	"syscall"
)

func seriesAnchor(info os.FileInfo, id string) string {
	return matchDigest(id, fmt.Sprint(info.Sys().(*syscall.Stat_t).Ino))
}
