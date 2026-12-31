//go:build !linux

package processing

import "os"

const readReceiptFlags = os.O_RDONLY

func hardlink(*os.File, *os.Root, string) error { return ErrLink }

func identity(os.FileInfo) (uint64, uint64)   { return 0, 0 }
func exchange(*os.Root, string, string) error { return ErrExchange }

func freeBytes(root *os.Root) *uint64        { return nil }
func moveNew(*os.Root, string, string) error { return ErrExchange }

func setCopyTime(*os.File, int64) bool { return false }
