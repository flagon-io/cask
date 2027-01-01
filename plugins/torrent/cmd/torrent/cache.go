package main

import (
	"os"
	"strconv"
	"time"
)

func (e *engine) cacheLimit() int64 {
	raw := os.Getenv("CASK_STREAM_CACHE_GIB")
	if raw == "" {
		return 16 << 30
	}
	n, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || n > 1024 {
		return 0
	}
	return int64(n) << 30
}

// The cache lives in a freshly created private directory. Only remove
// the names this single-file store creates, never a library or download tree.
func (e *engine) discard(j *transfer) {
	if j.cache == "" {
		return
	}
	if j.torrent != nil {
		j.torrent.Drop()
	}
	j.closeStorage()
	if root, err := os.OpenRoot(j.cache); err == nil {
		for _, name := range []string{j.name, j.name + ".part", ".torrent.db", ".torrent.db-shm", ".torrent.db-wal"} {
			_ = root.Remove(name)
		}
		root.Close()
	}
	if err := os.Remove(j.cache); err != nil {
		println("Temporary stream cache needs cleanup")
	}
	delete(e.jobs, j.hash)
}
func (e *engine) clearCache() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.cache != "" && j.active == 0 {
			e.discard(j)
		}
	}
}

func (e *engine) expire(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.cache != "" && j.active == 0 && now.Sub(j.last) > 10*time.Minute {
			e.discard(j)
		}
	}
}
