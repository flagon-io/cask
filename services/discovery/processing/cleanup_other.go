//go:build !linux

package processing

import "os"

func totalBytes(*os.Root) uint64 { return 0 }

func LibraryUsage(string) (uint64, int, bool) { return 0, 0, false }
func (Receipt) Removable(string) bool         { return false }
func Retire(string, Receipt, string) error    { return ErrChanged }
