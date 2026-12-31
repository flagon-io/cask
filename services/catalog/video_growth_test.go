package catalog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVideoGrowth(t *testing.T) {
	root := t.TempDir()
	s := &Service{library: root, configPath: filepath.Join(t.TempDir(), "config.json")}
	ctx := t.Context()
	db, err := s.openVideoIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const name = "Movies/Sunrise (2020)/Sunrise.mkv"
	collectionFile(t, root, name)
	start := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	check := func(day int, size, change, projected int64) {
		t.Helper()
		if err := os.Truncate(filepath.Join(root, name), size); err != nil {
			t.Fatal(err)
		}
		if err := s.scanVideos(ctx, db, start.AddDate(0, 0, day), nil); err != nil {
			t.Fatal(err)
		}
		page, err := videoIndexPage(ctx, db, "all", "not a match", 0)
		if err != nil || page.Total != 0 || page.Growth == nil {
			t.Fatal(err, page)
		}
		g := page.Growth
		if g.Bytes != size || g.ChangeBytes != change {
			t.Fatal(g)
		}
		if projected < 0 && g.ProjectedBytes != nil || projected >= 0 && (g.ProjectedBytes == nil || *g.ProjectedBytes != projected) {
			t.Fatal(g)
		}
	}
	check(0, 100, 0, -1)
	check(0, 200, 0, -1)
	check(3, 300, 100, -1)
	check(10, 500, 300, 1400)
	check(11, 10, -190, 0)
	check(40, 800, 300, 1100)
	check(90, 100, 0, -1)
}
