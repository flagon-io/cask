package processing

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// Build a small stored RAR4 volume from scratch, including header and data CRCs.
func testRAR(name string, payload []byte) []byte {
	return testRARPart(name, payload, 0, len(payload))
}

func testRARPart(name string, payload []byte, start, end int) []byte {
	var flags, volume, next uint16
	if start > 0 {
		flags |= 1
		volume = 1
	}
	crc := crc32.ChecksumIEEE(payload)
	if end < len(payload) {
		flags |= 2
		volume = 1
		next = 1
		crc = crc32.ChecksumIEEE(payload[start:end])
	}
	var b bytes.Buffer
	b.WriteString("Rar!\x1a\x07\x00")
	le := binary.LittleEndian
	block := func(kind byte, flags uint16, body []byte) {
		h := make([]byte, 5)
		h[0] = kind
		le.PutUint16(h[1:], flags)
		le.PutUint16(h[3:], uint16(7+len(body)))
		h = append(h, body...)
		b.Write(le.AppendUint16(nil, uint16(crc32.ChecksumIEEE(h))))
		b.Write(h)
	}
	block(0x73, volume, make([]byte, 6))
	header := make([]byte, 25)
	le.PutUint32(header, uint32(end-start))
	le.PutUint32(header[4:], uint32(len(payload)))
	header[8] = 3
	le.PutUint32(header[9:], crc)
	header[17] = 20
	header[18] = 0x30
	le.PutUint16(header[19:], uint16(len(name)))
	le.PutUint32(header[21:], 0100644)
	block(0x74, 0x8000|flags, append(header, name...))
	b.Write(payload[start:end])
	block(0x7b, next, nil)
	return b.Bytes()
}

func TestArchiveQuarantine(t *testing.T) {
	payload := []byte("fixture media")
	const video = "release/Episode.S01E01.mkv"
	zipped := func(names ...string) []byte {
		var b bytes.Buffer
		zw := zip.NewWriter(&b)
		for _, name := range names {
			h := &zip.FileHeader{Name: name, Method: zip.Store}
			if name == "link" {
				h.SetMode(os.ModeSymlink | 0777)
			}
			if name == "locked.mkv" {
				h.Flags = 1
			}
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(payload); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	corrupt := func(data []byte) []byte { data[bytes.Index(data, payload)] ^= 1; return data }
	missing := func(data []byte) []byte { return data[:len(data)-22] }
	mismatch := missing(zipped(video))
	mismatch[30] ^= 1
	partial := zipped(video)
	badFooter := append(missing(zipped(video)), []byte("invalid")...)
	large := zipped(video)
	binary.LittleEndian.PutUint32(large[bytes.Index(large, []byte("PK\x01\x02"))+24:], 2<<30)
	for _, tc := range []struct {
		name, ext string
		data      []byte
		want      error
	}{
		{"zip", ".zip", zipped("sample.mkv", video, "extras/other.mp4", "readme.txt"), nil},
		{"missing footer", ".zip", missing(zipped("sample.mkv", video)), nil},
		{"partial footer", ".zip", partial[:len(partial)-10], nil},
		{"contradictory footer", ".zip", badFooter, ErrArchive},
		{"missing directory bytes", ".zip", partial[:len(partial)-23], ErrArchive},
		{"mismatched headers", ".zip", mismatch, ErrArchive},
		{"missing footer corrupted video", ".zip", missing(corrupt(zipped(video))), ErrArchive},
		{"missing footer duplicate", ".zip", missing(zipped(video, video)), ErrArchiveMatch},
		{"missing footer unsafe", ".zip", missing(zipped("../bad", video)), ErrArchive},
		{"missing footer locked", ".zip", missing(zipped("locked.mkv")), ErrArchive},
		{"rar", ".rar", testRAR(video, payload), nil},
		{"crc", ".zip", corrupt(zipped(video)), ErrArchive},
		{"rar crc", ".rar", corrupt(testRAR(video, payload)), ErrArchive},
		{"rar parent", ".rar", testRAR("../bad.mp4", payload), ErrArchive},
		{"duplicate", ".zip", zipped(video, video), ErrArchiveMatch},
		{"ambiguous", ".zip", zipped(video, "other.mp4"), ErrArchiveMatch},
		{"sample", ".zip", zipped("Sample/clip.webm"), ErrArchiveMatch},
		{"parent", ".zip", zipped(video, "../escape"), ErrArchive},
		{"absolute", ".zip", zipped("/escape", video), ErrArchive},
		{"backslash", ".zip", zipped(video, "dir\\bad"), ErrArchive},
		{"symlink", ".zip", zipped(video, "link"), ErrArchive},
		{"encrypted", ".zip", zipped("locked.mkv"), ErrArchivePassword},
		{"nested", ".zip", zipped(video, "other.rar"), ErrArchive},
		{"limit", ".zip", large, ErrArchiveLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, l := t.TempDir(), t.TempDir()
			name := "download" + tc.ext
			file := filepath.Join(d, name)
			if err := os.WriteFile(file, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			a, err := Unpack(t.Context(), d, l, name, int64(len(tc.data)), nil, 1, 0, func(string) bool { return true })
			if err != tc.want {
				t.Fatalf("got %v want %v", err, tc.want)
			}
			if a != nil {
				data, err := os.ReadFile(filepath.Join(l, a.staged.Path))
				if err != nil || !bytes.Equal(data, payload) || a.Member != video || !a.current() || a.source.Path != name {
					t.Fatal("wrong video", err)
				}
				a.Close()
			}
			if files, err := os.ReadDir(l); err != nil || len(files) != 0 {
				t.Fatal("left staged files", files, err)
			}
			if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, tc.data) {
				t.Fatal("changed original")
			}
		})
	}
}
