package config

import "testing"

func TestStorageLayouts(t *testing.T) {
	for _, name := range []string{"CASK_SHARED_DATA_DIR", "CASK_DOWNLOAD_ROOT", "CASK_DELUGE_DOWNLOAD_ROOT", "CASK_DOWNLOAD_DIR", "CASK_LIBRARY_DIR"} {
		t.Setenv(name, "")
	}
	if got := MediaStorage(); got != (Storage{Library: "/library", Downloads: "/downloads"}) {
		t.Fatal(got)
	}
	t.Setenv("CASK_DELUGE_DOWNLOAD_ROOT", "/legacy")
	if got := MediaStorage(); got.ClientRoot != "/legacy" || got.Shared {
		t.Fatal(got)
	}
	t.Setenv("CASK_SHARED_DATA_DIR", "/data")
	if got := MediaStorage(); got != (Storage{Shared: true, Library: "/data/media", Downloads: "/data/torrents", ClientRoot: "/data/torrents"}) {
		t.Fatal(got)
	}
	t.Setenv("CASK_DOWNLOAD_ROOT", "/client")
	if got := MediaStorage(); got.ClientRoot != "/client" {
		t.Fatal(got)
	}
}
