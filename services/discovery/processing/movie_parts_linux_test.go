package processing

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestImportMovieParts(t *testing.T) {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " unavailable")
		}
	}
	ctx := t.Context()
	src := t.TempDir()
	a := filepath.Join(src, "Film.2024.Extended.CD1.mp4")
	b := filepath.Join(src, "Film.2024.Extended.CD2.mp4")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", "1", "-c:v", "mpeg4", "-threads", "1", "-c:a", "aac", a)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	data, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"selective", "transcode"} {
		t.Run(mode, func(t *testing.T) {
			if err := os.WriteFile(b, data, 0600); err != nil {
				t.Fatal(err)
			}
			var parts []Receipt
			for _, p := range []string{a, b} {
				part, ok := DownloadReceipt(src, filepath.Base(p), int64(len(data)))
				if !ok {
					t.Fatal("missing input")
				}
				parts = append(parts, part)
			}
			dst := t.TempDir()
			var set MovieSet
			var reported [3]bool
			m := Movie{Title: "Film", Year: "2024", TMDBID: 2, VerifiedQuality: "720p", Set: &set, Shared: mode == "selective", Transcode: true, ReuseStreams: mode == "selective", BeforePublish: func() bool { return true }}
			m.Report = func(p Progress) {
				if p.Discs == 2 && p.Disc >= 1 && p.Disc <= 2 {
					reported[p.Disc] = true
				}
			}
			if err := ImportMovieParts(t.Context(), src, dst, m, parts); err != nil {
				t.Fatal(err)
			}
			if !set.Valid(parts) || set.Conversion != mode || !reported[1] || !reported[2] {
				t.Fatal("missing converted receipts or progress")
			}
			for i, out := range set.Files {
				if filepath.Ext(out.Path) != ".mkv" || out.Inode == parts[i].Inode || out.Health(dst) != "verified" {
					t.Fatal("invalid output")
				}
			}
			first := set.Files[0]
			for _, failure := range []string{"cancel", "budget", "ownership"} {
				t.Run(failure, func(t *testing.T) {
					ctx, cancel := context.WithCancel(t.Context())
					defer cancel()
					attempt := m
					attempt.Set = &MovieSet{}
					var second bool
					attempt.Report = func(p Progress) {
						if p.Disc == 2 {
							second = true
							if failure == "cancel" {
								cancel()
							}
						}
					}
					if failure == "budget" {
						attempt.MaxOutputBytes = uint64(first.Size) + 1024
					}
					attempt.BeforePublish = func() bool { return failure != "ownership" }
					root := t.TempDir()
					err := ImportMovieParts(ctx, src, root, attempt, parts)
					if err == nil || !second || failure == "budget" && !errors.Is(err, ErrOutputLimit) {
						t.Fatalf("second=%t err=%v", second, err)
					}
					if entries, err := os.ReadDir(filepath.Join(root, filepath.Dir(filepath.Dir(first.Path)))); err != nil || len(entries) != 0 {
						t.Fatal("staged files remain", entries, err)
					}
				})
			}
			if err := os.Remove(filepath.Join(dst, set.Files[1].Path)); err != nil {
				t.Fatal(err)
			}
			wrong := m
			wrong.ReuseStreams = !m.ReuseStreams
			if _, err := set.Restore(t.Context(), src, dst, wrong, parts, 2); !errors.Is(err, ErrSource) {
				t.Fatal("changed conversion accepted", err)
			}
			m.MaxOutputBytes = uint64(first.Size)
			if _, err := set.Restore(t.Context(), src, dst, m, parts, 2); !errors.Is(err, ErrOutputLimit) {
				t.Fatal("survivor not counted", err)
			}
			m.MaxOutputBytes = 0
			got, err := set.Restore(t.Context(), src, dst, m, parts, 2)
			if err != nil || !got.Valid(parts) || got.Files[0] != first || first.Health(dst) != "verified" || got.Files[1].Health(dst) != "verified" {
				t.Fatal("repair", err)
			}
			for _, p := range parts {
				if receipt, ok := DownloadReceipt(src, p.Path, p.Size); !ok || receipt != p {
					t.Fatal("original changed")
				}
			}
		})
	}
	for _, test := range []string{"copy", "hardlink", "edition", "wrong edition", "duplicate", "conflict", "ownership", "changed", "bad second part", "cancel"} {
		t.Run(test, func(t *testing.T) {
			dst := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			second := data
			if test == "bad second part" {
				second = []byte("invalid")
			}
			if err := os.WriteFile(b, second, 0600); err != nil {
				t.Fatal(err)
			}
			first, ok := DownloadReceipt(src, filepath.Base(a), int64(len(data)))
			if !ok {
				t.Fatal("first")
			}
			last, ok := DownloadReceipt(src, filepath.Base(b), int64(len(second)))
			if !ok {
				t.Fatal("last")
			}
			if test == "duplicate" {
				last = first
			}
			var set MovieSet
			m := Movie{Set: &set, Title: "Film", Year: "2024", TMDBID: 2, VerifiedQuality: "720p", Shared: test == "hardlink"}
			if test == "edition" {
				m.MovieEdition = "extended"
			}
			if test == "wrong edition" {
				m.MovieEdition = "theatrical"
			}
			dir, name, err := m.destination()
			if err != nil {
				t.Fatal(err)
			}
			final := filepath.Join(dst, dir)
			m.BeforePublish = func() bool {
				if _, err := os.Stat(final); !os.IsNotExist(err) {
					t.Fatal("published before check")
				}
				switch test {
				case "conflict":
					if err := os.Mkdir(final, 0700); err != nil {
						t.Fatal(err)
					}
				case "changed":
					if err := os.Rename(b, b+".saved"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(b, data, 0600); err != nil {
						t.Fatal(err)
					}
				case "cancel":
					cancel()
				}
				return test != "ownership"
			}
			parts := []Receipt{first, last}
			err = ImportMovieParts(ctx, src, dst, m, parts)
			success := test == "copy" || test == "hardlink" || test == "edition"
			if (err == nil) != success {
				t.Fatalf("publish: %v", err)
			}
			entries, err := os.ReadDir(filepath.Dir(final))
			want := 0
			if success || test == "conflict" {
				want = 1
			}
			if err != nil || len(entries) != want {
				t.Fatalf("unexpected staged entries %v %v", entries, err)
			}
			if test == "conflict" {
				if files, err := os.ReadDir(final); err != nil || len(files) != 0 {
					t.Fatal("existing directory replaced")
				}
			}
			for i, p := range []string{a, b} {
				orig, err := os.ReadFile(p)
				expected := data
				if i == 1 {
					expected = second
				}
				if err != nil || !bytes.Equal(orig, expected) {
					t.Fatal("original changed")
				}
				if !success {
					continue
				}
				installed := filepath.Join(final, name+" - Disc "+[]string{"1", "2"}[i]+" of 2.mp4")
				if test == "edition" {
					installed = filepath.Join(final, filepath.Base(dir)+DiscSuffix(i+1, 2)+" {edition-Extended}.mp4")
				}
				got, err := os.ReadFile(installed)
				if err != nil || !bytes.Equal(got, expected) {
					t.Fatal("wrong output", err)
				}
				srcInfo, _ := os.Stat(p)
				dstInfo, _ := os.Stat(installed)
				if os.SameFile(srcInfo, dstInfo) != m.Shared {
					t.Fatal("wrong import mode")
				}
			}
			if !success {
				if len(set.Files) != 0 || set.Folder != 0 {
					t.Fatal("published receipts for failed set")
				}
				return
			}
			if !set.Valid(parts) {
				t.Fatal("invalid receipts")
			}
			path := filepath.Join(dst, set.Files[1].Path)
			m.BeforePublish = func() bool { return true }
			if _, err := set.Restore(ctx, src, dst, m, parts, 2); err == nil {
				t.Fatal("replaced intact disc")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if test == "edition" {
				other := m
				other.MovieEdition = "theatrical"
				if _, err := set.Restore(ctx, src, dst, other, parts, 2); err == nil {
					t.Fatal("restored a different cut")
				}
			}
			for _, scenario := range []string{"wrong source", "other video", "ownership", "race", "moved folder", "restore"} {
				t.Run(scenario, func(t *testing.T) {
					source := parts
					extra := filepath.Join(final, "film.avi")
					if scenario == "wrong source" {
						source = []Receipt{last, first}
					}
					m.BeforePublish = func() bool {
						switch scenario {
						case "other video":
							if err := os.WriteFile(extra, data, 0600); err != nil {
								t.Fatal(err)
							}
						case "race":
							if err := os.WriteFile(path, []byte("other"), 0600); err != nil {
								t.Fatal(err)
							}
						case "moved folder":
							if err := os.Rename(final, final+".saved"); err != nil {
								t.Fatal(err)
							}
							if err := os.Mkdir(final, 0700); err != nil {
								t.Fatal(err)
							}
						}
						return scenario != "ownership"
					}
					got, err := set.Restore(ctx, src, dst, m, source, 2)
					if scenario == "restore" {
						if err != nil || !got.Valid(parts) || got.Files[1].Health(dst) != "verified" || got.Files[1].Modified != set.Files[1].Modified || got.Files[1].Path != set.Files[1].Path {
							t.Fatalf("failed restore %v", err)
						}
						if first.DownloadHealth(src) != "verified" || last.DownloadHealth(src) != "verified" || got.Files[0] != set.Files[0] || got.Files[0].Health(dst) != "verified" {
							t.Fatal("originals or survivor changed")
						}
						return
					}
					if err == nil {
						t.Fatal("accepted unsafe repair")
					}
					switch scenario {
					case "race":
						if body, err := os.ReadFile(path); err != nil || string(body) != "other" {
							t.Fatal("replaced concurrent file")
						}
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
					case "other video":
						if err := os.Remove(extra); err != nil {
							t.Fatal(err)
						}
					case "moved folder":
						if err := os.Remove(final); err != nil {
							t.Fatal(err)
						}
						if err := os.Rename(final+".saved", final); err != nil {
							t.Fatal(err)
						}
					}
					if set.Files[1].Health(dst) != "missing" {
						t.Fatal("published on failure")
					}
				})
			}
		})
	}
}
