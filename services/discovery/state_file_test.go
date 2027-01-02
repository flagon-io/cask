package discovery

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestDiscoveryStateGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	original := []byte(`{"requests":[]}`)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	read := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	invalid := s.state
	invalid.Encoder = "private-test-value"
	if err = s.commit(invalid); err == nil || !strings.Contains(err.Error(), "encoder") || strings.Contains(err.Error(), invalid.Encoder) {
		t.Fatal("unsafe validation error", err)
	}
	if !bytes.Equal(read(path), original) || s.state.Encoder != "" {
		t.Fatal("invalid commit changed state")
	}
	if err = s.commit(s.state); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(path+".previous"), original) {
		t.Fatal("missing startup backup")
	}
	one := read(path)
	if !bytes.Contains(one, []byte(`"schema_version":1`)) {
		t.Fatal("missing version")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.commit(s.state); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(path+".previous"), one) || !bytes.Equal(read(path+".older"), original) {
		t.Fatal("incorrect rotation")
	}
	for _, raw := range []string{`null`, `{} {}`, `{"schema_version":2}`, `{"future":1}`, `{"policy":{"future":true}}`, `{"encoder":"private-test-value"}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, DefaultTMDBURL); !errors.Is(err, ErrStateUnavailable) || strings.Contains(err.Error(), "private-test-value") {
			t.Fatal("unsupported state was not isolated", err)
		}
		if string(read(path)) != raw || !bytes.Equal(read(path+".previous"), one) {
			t.Fatal("replaced original or backup on load error")
		}
	}
}

func TestCleanupIdentities(t *testing.T) {
	var c cleanupState
	c.Policy = c.policy()
	c.Policy.Enabled = true
	c.Policy.Revision = 1
	c.Due = time.Now()
	uuid, _ := ident.NewV7()
	for _, id := range []string{uuid, strings.Repeat("ab", 16), strings.Repeat("g", 32), strings.Repeat("a", 31), ""} {
		c.Pending = []pendingCleanup{{ID: id, Revision: 1, File: processing.Receipt{Sample: "test"}}}
		if c.valid() != (id == uuid || id == strings.Repeat("ab", 16)) {
			t.Fatalf("unexpected cleanup validation for %q", id)
		}
	}
}

func TestUnavailableUpgradeIsRetryable(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConnectCatalog("http://127.0.0.1:1", "test"); err != nil {
		t.Fatal(err)
	}
	s.roots.library = filepath.Join(t.TempDir(), "offline")
	job := fulfillmentJob{Upgrade: true, Installed: &installedRelease{File: processing.Receipt{Inode: 1, Path: "Movies/test.mkv"}}}
	if got := s.monitorAvailability(t.Context(), contract.Media{Kind: "movie", TMDBID: 1}, job); got != "unknown" {
		t.Fatal(got)
	}
	job.Upgrade = false
	if got := s.monitorAvailability(t.Context(), contract.Media{Kind: "movie", TMDBID: 1}, job); got != "changed" {
		t.Fatal(got)
	}
}
