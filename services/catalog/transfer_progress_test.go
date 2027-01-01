package catalog

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestTransferPositionHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	open := func() *Service {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		db, err := s.progressStore()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return s
	}
	s := open()
	ctx := t.Context()
	id, video := strings.Repeat("a", 64), strings.Repeat("b", 64)
	link := contract.PlaybackLink{Transfer: id, Video: video}
	in := contract.PlaybackWrite{PlaybackPosition: contract.PlaybackPosition{Seconds: 12, Duration: 100}}
	for _, viewer := range []string{"a", "b", "c"} {
		if _, err := s.writePosition(viewer, id, in, true); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.transferPosition(ctx, "d", id); err != nil || p.Progress != nil || p.Video != "" {
		t.Fatalf("leak %#v %v", p, err)
	}
	in.Seconds = 37
	if _, err := s.savePosition("b", video, in); err != nil {
		t.Fatal(err)
	}
	if err := s.linkTransfer(ctx, link); err != nil {
		t.Fatal(err)
	}
	s.progressDB.Close()
	s = open()
	if err := s.linkTransfer(ctx, link); err != nil {
		t.Fatal(err)
	}
	if p, err := s.transferPosition(ctx, "a", id); err != nil || p.Video != video || p.Progress == nil || p.Progress.Seconds != 12 {
		t.Fatalf("lost position %#v %v", p, err)
	}
	link.Video = strings.Repeat("c", 64)
	if err := s.linkTransfer(ctx, link); !errors.Is(err, staleProgress) {
		t.Fatalf("different generation: %v", err)
	}
	in.Revision = 1
	in.Seconds = 42
	if _, err := s.writePosition("b", id, in, true); !errors.Is(err, staleProgress) {
		t.Fatalf("overwrite: %v", err)
	}
	if _, err := s.writePosition("a", id, in, true); err != nil {
		t.Fatal(err)
	}
	in.Seconds = 50
	if _, err := s.savePosition("a", video, in); !errors.Is(err, staleProgress) {
		t.Fatalf("stale library session: %v", err)
	}
	for viewer, want := range map[string]float64{"a": 42, "b": 37, "c": 12} {
		tracks := []contract.PlaybackTrack{{ID: video}, {ID: link.Video}}
		if err := s.loadProgress(viewer, tracks); err != nil {
			t.Fatal(err)
		}
		if tracks[0].Progress == nil || tracks[0].Progress.Seconds != want || tracks[1].Progress != nil {
			t.Fatalf("wrong position for %s: %#v", viewer, tracks)
		}
	}
}
