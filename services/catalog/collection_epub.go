package catalog

import (
	"archive/zip"
	"encoding/binary"
	"encoding/xml"
	"io"
	"io/fs"
	"os"
	"strings"
)

// Never unpack books or follow document references. Bound the central
// directory and the two XML documents independently from the book size.
type bookIndex struct {
	f    *os.File
	left int
}

func (b *bookIndex) ReadAt(p []byte, off int64) (int, error) {
	if len(p) > b.left {
		return 0, errCollection
	}
	b.left -= len(p)
	n, err := b.f.ReadAt(p, off)
	if n == 56 && string(p[:4]) == "PK\x06\x06" && binary.LittleEndian.Uint64(p[32:]) > 10000 {
		return 0, errCollection
	}
	return n, err
}

func (t *collectionTags) isbn(v string) {
	id := strings.ToLower(strings.TrimSpace(v))
	id = strings.NewReplacer("-", "", " ", "").Replace(strings.TrimPrefix(id, "urn:isbn:"))
	if !validISBN(id) || t.ProviderID != "" && t.ProviderID != "isbn:"+id {
		t.Conflict = true
		return
	}
	t.ProviderID = "isbn:" + id
}

func epubTags(f *os.File, size int64) collectionTags {
	bad := collectionTags{Unreadable: true}
	zr, err := zip.NewReader(&bookIndex{f, 4 << 20}, size)
	if err != nil || len(zr.File) > 10000 {
		return bad
	}
	read := func(name string, dst any) bool {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			return false
		}
		var doc *zip.File
		for _, entry := range zr.File {
			if entry.Name == name {
				if doc != nil || !entry.Mode().IsRegular() || entry.Flags&1 != 0 || entry.UncompressedSize64 > 512<<10 || entry.CompressedSize64 > 512<<10 {
					return false
				}
				doc = entry
			}
		}
		if doc == nil {
			return false
		}
		r, err := doc.Open()
		if err != nil {
			return false
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, 512<<10+1))
		return err == nil && len(data) <= 512<<10 && xml.Unmarshal(data, dst) == nil
	}
	var container struct {
		XMLName xml.Name `xml:"container"`
		Roots   []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if !read("META-INF/container.xml", &container) || len(container.Roots) != 1 {
		return bad
	}
	var book struct {
		XMLName   xml.Name `xml:"package"`
		Titles    []string `xml:"metadata>title"`
		Creators  []string `xml:"metadata>creator"`
		Language  string   `xml:"metadata>language"`
		Publisher string   `xml:"metadata>publisher"`
		IDs       []struct {
			Scheme string `xml:"scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"metadata>identifier"`
	}
	if !read(container.Roots[0].Path, &book) || len(book.Titles) == 0 {
		return bad
	}
	t := collectionTags{Title: tagText(book.Titles[0]), Creator: tagText(strings.Join(book.Creators, ", ")), Language: tagText(book.Language), Publisher: tagText(book.Publisher)}
	for _, id := range book.IDs {
		if strings.EqualFold(id.Scheme, "isbn") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(id.Value)), "urn:isbn:") {
			t.isbn(id.Value)
		}
	}
	return t
}
