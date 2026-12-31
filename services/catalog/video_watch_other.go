//go:build !linux

package catalog

// The same setting reconciles on a timer where inotify is unavailable.
func newDirectoryWatch() directoryWatch { return nil }
