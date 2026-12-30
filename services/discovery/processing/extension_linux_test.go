package processing

import (
	"os"
	"testing"
)

func TestExtensionInterruption(t *testing.T) {
	for _, pair := range [][2]string{{"Film.mkv", "Film.mp4"}, {"Film (2025) [720p].mkv", "Film (2025).mkv"}, {"Series - S01E04 [WEBDL-720p][x264].webm", "Series - S01E04.mkv"}} {
		t.Run(pair[0], func(t *testing.T) { checkInterruptedRename(t, pair[0], pair[1]) })
	}
}

func checkInterruptedRename(t *testing.T, old, next string) {
	dir := t.TempDir()
	hidden := ".cask-018f955a-3dac-7000-8000-000000000000.previous"
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	put := func(name, data string) Receipt {
		t.Helper()
		must(root.WriteFile(name, []byte(data), 0600))
		info, e := root.Stat(name)
		must(e)
		r := receipt(name, info)
		f, e := root.Open(name)
		must(e)
		defer f.Close()
		r.Sample, e = sampleFile(f, info.Size())
		must(e)
		return r
	}
	original := put(old, "original")
	saved := original
	saved.Path = hidden
	incoming := put(hidden, "new")
	incoming.Path = next
	x := ExtensionSwap{Current: original, Incoming: incoming, Backup: saved}
	bad := x
	bad.Incoming.Path = "Other.mp4"
	if bad.Apply(dir) != ErrChanged {
		t.Fatal("changed stem")
	}
	occupant := put(next, "other")
	if x.Apply(dir) != ErrExists || x.Recover(dir) || !occupant.Matches(dir) || !original.Matches(dir) {
		t.Fatal("overwrote occupant")
	}
	must(root.Remove(next))
	must(moveNew(root, hidden, next))
	if x.Recover(dir) || !original.Matches(dir) || !incoming.matches(root, hidden) {
		t.Fatal("first move was not safely reversed")
	}
	must(x.Apply(dir))
	if !x.Recover(dir) || !x.Recover(dir) || !incoming.Matches(dir) || !saved.Matches(dir) || original.Health(dir) != "missing" {
		t.Fatal("interruption after second move")
	}
	if x.Apply(dir) == nil || !incoming.Matches(dir) || !saved.Matches(dir) {
		t.Fatal("stale replay")
	}
}
