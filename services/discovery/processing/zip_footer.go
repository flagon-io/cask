package processing

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"os"
)

// Recover only a missing ZIP32 end record. Require a complete directory
// and an exact, contiguous chain of local headers starting at byte zero.
// Never scan for an isolated video signature or modify the seeding archive.
func recoverZIPFooter(f *os.File, size int64) (*zip.Reader, error) {
	if size < 76 || size >= 1<<32-22 {
		return nil, ErrArchive
	}
	tail := make([]byte, min(size, 1<<20))
	if _, err := f.ReadAt(tail, size-int64(len(tail))); err != nil {
		return nil, ErrArchive
	}
	start := bytes.Index(tail, []byte("PK\x01\x02"))
	if start < 0 {
		return nil, ErrArchive
	}
	directory := size - int64(len(tail)-start)
	entries := tail[start:]
	var count int
	var offset int64
	u16, u32 := binary.LittleEndian.Uint16, binary.LittleEndian.Uint32
	for len(entries) >= 46 && string(entries[:4]) == "PK\x01\x02" {
		count++
		flags, method := u16(entries[8:]), u16(entries[10:])
		length := int(u16(entries[28:]))
		next := 46 + length + int(u16(entries[30:])) + int(u16(entries[32:]))
		if count > archiveEntries || next > len(entries) || length == 0 || length > 4096 ||
			flags & ^uint16(0x080e) != 0 || method != zip.Store && method != zip.Deflate ||
			u16(entries[34:]) != 0 || int64(u32(entries[42:])) != offset ||
			u32(entries[24:]) == 0xffffffff || u32(entries[20:]) == 0xffffffff {
			return nil, ErrArchive
		}
		local := make([]byte, 30+length)
		if _, err := f.ReadAt(local, offset); err != nil || string(local[:4]) != "PK\x03\x04" ||
			u16(local[6:]) != flags || u16(local[8:]) != method || int(u16(local[26:])) != length ||
			!bytes.Equal(local[30:], entries[46:46+length]) {
			return nil, ErrArchive
		}
		offset += int64(len(local)) + int64(u16(local[28:])) + int64(u32(entries[20:]))
		checks := local[14:26]
		if flags&8 != 0 {
			var descriptor [16]byte
			if _, err := f.ReadAt(descriptor[:], offset); err != nil || string(descriptor[:4]) != "PK\x07\x08" {
				return nil, ErrArchive
			}
			checks = descriptor[4:]
			offset += 16
		}
		if !bytes.Equal(checks, entries[16:28]) || offset > directory {
			return nil, ErrArchive
		}
		entries = entries[next:]
	}
	if count == 0 || count >= 65535 || offset != directory || len(entries) >= 22 {
		return nil, ErrArchive
	}
	end := size - int64(len(entries))
	var footer [22]byte
	copy(footer[:], "PK\x05\x06")
	binary.LittleEndian.PutUint16(footer[8:], uint16(count))
	binary.LittleEndian.PutUint16(footer[10:], uint16(count))
	binary.LittleEndian.PutUint32(footer[12:], uint32(end-directory))
	binary.LittleEndian.PutUint32(footer[16:], uint32(directory))
	if !bytes.HasPrefix(footer[:], entries) {
		return nil, ErrArchive
	}
	// Replace just the tail in memory. All payload reads still use the
	// original pinned descriptor, with archive/zip doing CRC verification.
	reader := &zipWithFooter{file: f, end: end, footer: bytes.NewReader(footer[:])}
	zr, err := zip.NewReader(reader, end+22)
	if err != nil || len(zr.File) != count {
		return nil, ErrArchive
	}
	return zr, nil
}

type zipWithFooter struct {
	file   *os.File
	end    int64
	footer *bytes.Reader
}

func (z *zipWithFooter) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, io.EOF
	}
	n := 0
	if off < z.end {
		var err error
		n, err = z.file.ReadAt(p[:min(int64(len(p)), z.end-off)], off)
		if err != nil || n == len(p) {
			return n, err
		}
	}
	m, err := z.footer.ReadAt(p[n:], off+int64(n)-z.end)
	return n + m, err
}
