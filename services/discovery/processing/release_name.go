package processing

import (
	"path/filepath"

	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

func (x ExtensionSwap) normalizesRelease() bool {
	a, b := x.Current.Path, x.Incoming.Path
	if filepath.Dir(a) != filepath.Dir(b) || filepath.Clean(b) != b || x.Current.Sample == "" || x.Incoming.Sample == "" {
		return false
	}
	stem, _ := medianame.ReleaseStem(strings.TrimSuffix(filepath.Base(a), filepath.Ext(a)))
	return stem != "" && stem+filepath.Ext(b) == filepath.Base(b)
}
