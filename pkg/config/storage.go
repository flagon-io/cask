package config

import (
	"os"
	"path/filepath"
)

type Storage struct {
	ClientRoot, Downloads, Library string
	Shared                         bool
}

// Shared storage is an explicit installation choice. Older instances retain
// their isolated mounts, remote prefix and independent copies by default.
func MediaStorage() Storage {
	if base := os.Getenv("CASK_SHARED_DATA_DIR"); base != "" {
		return Storage{ClientRoot: Env("CASK_DOWNLOAD_ROOT", "/data/torrents"), Downloads: filepath.Join(base, "torrents"), Library: filepath.Join(base, "media"), Shared: true}
	}
	return Storage{ClientRoot: Env("CASK_DOWNLOAD_ROOT", Env("CASK_DELUGE_DOWNLOAD_ROOT", "")), Downloads: Env("CASK_DOWNLOAD_DIR", "/downloads"), Library: Env("CASK_LIBRARY_DIR", "/library")}
}
