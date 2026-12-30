package processing

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// RAR 5 shared dictionary, generated with rar a -s -md128k -m4 -ts- -ma5.
// The first file is "test episode\n" repeated 10000 times. The second
// repeats those bytes with "finale\n" appended. No external tools at runtime.
const solidEpisodes = "UmFyIRoHAQDGWuDQDAEFCAQHAQGAgICAAGt1pjIqAgLAgAAE0PcHpIMCI+d2w4AEARZTYW1wbGUuU2hvdy5TMDFFMDEubWt2xqE9M0Qz+jLegqjizC5WpSH9LvEfPNj1h95V5uv9v3K0/6BNrf9Am8P+gTeH/QJvD/oE3h/0Cbw/6BN4f9Am8MGm8fwqAgK6gAAE1/cHpIMCfbmFocAEARZTYW1wbGUuU2hvdy5TMDFFMDIubWt2xag3I1UEP5MmtcaFCnP/Wfw5P+yhF7E/L/Q283+ht5v9Dbzf6G3m/0NvN/obeb/Q283+htx9+55/0B13VlEDBQQA"

func TestSolidEpisodes(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(solidEpisodes)
	if err != nil {
		t.Fatal(err)
	}
	first := bytes.Repeat([]byte("test episode\n"), 10000)
	second := append(bytes.Clone(first), "finale\n"...)
	for _, tc := range []struct {
		name, match string
		want        []byte
		fail        error
		damage      int
	}{
		{"second from shared dictionary", "S01E02", second, nil, 0},
		{"first only", "S01E01", first, nil, 0},
		{"ambiguous season", "S01", nil, ErrArchiveMatch, 0},
		{"missing episode", "S02", nil, ErrArchiveMatch, 0},
		{"damaged prior member", "S01E02", nil, ErrArchive, 85},
		{"damaged later member", "S01E01", nil, ErrArchive, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, library := t.TempDir(), t.TempDir()
			original := bytes.Clone(data)
			if tc.damage != 0 {
				original[tc.damage] ^= 0x10
			}
			p := filepath.Join(root, "season.rar")
			if err := os.WriteFile(p, original, 0600); err != nil {
				t.Fatal(err)
			}
			a, err := Unpack(t.Context(), root, library, "season.rar", int64(len(original)), nil, 1, 0, func(name string) bool { return strings.Contains(name, tc.match) })
			if err != tc.fail {
				t.Fatalf("got %v, want %v", err, tc.fail)
			}
			if a != nil {
				got, err := os.ReadFile(filepath.Join(library, a.staged.Path))
				if err != nil || !bytes.Equal(got, tc.want) || !a.current() {
					t.Fatal("incorrect episode or source receipt", err)
				}
				files, err := os.ReadDir(library)
				if err != nil || len(files) != 1 {
					t.Fatal("unexpected staged files")
				}
				a.Close()
			}
			if files, err := os.ReadDir(library); err != nil || len(files) != 0 {
				t.Fatal("left partial output")
			}
			if got, err := os.ReadFile(p); err != nil || !bytes.Equal(got, original) {
				t.Fatal("changed seeding file")
			}
		})
	}
}
