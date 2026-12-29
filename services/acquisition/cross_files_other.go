//go:build !linux

package acquisition

import (
	"context"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"os"
)

var errPiece = os.ErrInvalid

func stageSeed(context.Context, string, string, *os.Root, adapter.SeedLayout) error {
	return os.ErrInvalid
}
