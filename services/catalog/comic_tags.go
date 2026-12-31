package catalog

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"strings"
)

// Only read a unique, bounded root-level document. Never extract pages,
// follow links in the metadata or send identifiers to an external site.
func comicTags(f *os.File, size int64) collectionTags {
	bad := collectionTags{Unreadable: true}
	z, err := zip.NewReader(&bookIndex{f, 4 << 20}, size)
	if err != nil || len(z.File) > 10000 {
		return bad
	}
	var doc *zip.File
	for _, entry := range z.File {
		if !strings.EqualFold(entry.Name, "ComicInfo.xml") {
			continue
		}
		if doc != nil || !entry.Mode().IsRegular() || entry.Flags&1 != 0 || entry.UncompressedSize64 > 512<<10 || entry.CompressedSize64 > 512<<10 {
			return bad
		}
		doc = entry
	}
	if doc == nil {
		return collectionTags{}
	}
	r, err := doc.Open()
	if err != nil {
		return bad
	}
	defer r.Close()
	var data struct {
		XMLName   xml.Name `xml:"ComicInfo"`
		Series    []string
		Number    []string
		Publisher []string
	}
	b, err := io.ReadAll(io.LimitReader(r, 512<<10+1))
	if err != nil || len(b) > 512<<10 || xml.Unmarshal(b, &data) != nil {
		return bad
	}
	var t collectionTags
	for field, values := range map[*string][]string{&t.Title: data.Series, &t.Issue: data.Number, &t.Publisher: data.Publisher} {
		if len(values) > 1 {
			return collectionTags{Conflict: true}
		}
		if len(values) == 1 {
			*field = tagText(values[0])
			if *field == "" && strings.TrimSpace(values[0]) != "" {
				return bad
			}
		}
	}
	return t
}
