package acquisition

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestCrossSeedPieces(t *testing.T) {
	source := t.TempDir()
	file := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(source, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file("a", "123")
	file("b", "456789")
	if err := os.Symlink("a", filepath.Join(source, "link")); err != nil {
		t.Fatal(err)
	}
	layout := adapter.SeedLayout{PieceLength: 4, Files: []adapter.SeedMapping{
		{Source: "a", Destination: "show/e01.mkv", Size: 3}, {Source: "b", Destination: "show/e02.mkv", Size: 6},
	}}
	for _, chunk := range []string{"1234", "5678", "9"} {
		sum := sha1.Sum([]byte(chunk))
		layout.Pieces += string(sum[:])
	}
	dest, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	if err := stageSeed(t.Context(), source, ".", dest, layout); err != nil {
		t.Fatal(err)
	}
	if err := dest.WriteFile("show/e01.mkv", []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	if bytes, err := os.ReadFile(filepath.Join(source, "a")); err != nil || string(bytes) != "123" {
		t.Fatal("source changed")
	}
	if err := stageSeed(t.Context(), source, ".", dest, layout); err == nil {
		t.Fatal("overwrote existing file")
	}
	check := func(ctx context.Context) error {
		t.Helper()
		d, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		return stageSeed(ctx, source, ".", d, layout)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := check(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	layout.Files[0].Source = "link"
	if err := check(t.Context()); err == nil {
		t.Fatal("followed symlink")
	}
	layout.Files[0].Source = "a"
	for _, bad := range []string{"456780", "450789", "056789"} {
		file("b", bad)
		if err := check(t.Context()); !errors.Is(err, errPiece) {
			t.Fatal(err)
		}
	}
}
func TestCrossSeedMappingAndInterruption(t *testing.T) {
	x := &crossSeeds{storage: config.Storage{ClientRoot: "/downloads"}}
	client := savedConnection{}
	client.RemoteDownloadRoot = "/in"
	client.DownloadSubfolder = "client"
	if dir, ok := x.sourceFolder(client, "/in/movies"); !ok || dir != "client/movies" {
		t.Fatal(dir)
	}
	if _, ok := x.sourceFolder(client, "/insecure"); ok {
		t.Fatal("outside mapping")
	}
	t.Setenv("CASK_CROSS_SEED_DIR", "")
	t.Setenv("CASK_CROSS_SEED_ROOT", "")
	svc := &Service{path: filepath.Join(t.TempDir(), "acquisition.json")}
	if err := svc.ConfigureCrossSeeding(t.Context()); err != nil || svc.cross != nil {
		t.Fatal("expected opt-in")
	}
	if _, err := svc.createSeed(t.Context(), contract.CrossSeedCreate{}); err == nil {
		t.Fatal("queued without opt-in")
	}
	t.Setenv("CASK_CROSS_SEED_DIR", t.TempDir())
	t.Setenv("CASK_CROSS_SEED_ROOT", "/seeds")
	job := contract.CrossSeedJob{ID: "01912345-0000-7000-8000-000000000001", CandidateID: strings.Repeat("a", 64), TransferID: strings.Repeat("b", 64), TargetID: strings.Repeat("c", 64), Status: "verifying"}
	pending := job
	pending.ID = "01912345-0000-7000-8000-000000000002"
	pending.Status = "needs_review"
	pending.CandidateID = strings.Repeat("d", 64)
	data, _ := json.Marshal([]contract.CrossSeedJob{job, pending})
	if err := os.WriteFile(svc.path+".cross-seeds.json", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := svc.ConfigureCrossSeeding(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := svc.crossOverview().Jobs; len(got) != 2 || got[0].Status != "failed" || got[1].Status != "needs_review" {
		t.Fatal(got)
	}
}
