//go:build !linux

package catalog

import "os"

func seriesAnchor(_ os.FileInfo, id string) string { return matchDigest(id) }
func movieKey(string, os.FileInfo) string          { return "" }
