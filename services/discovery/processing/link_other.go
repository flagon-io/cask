//go:build !linux

package processing

import "os"

func hardlink(*os.File, *os.Root, string) error { return ErrLink }
