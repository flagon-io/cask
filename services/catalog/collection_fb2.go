package catalog

import (
	"encoding/xml"
	"io"
	"strings"
)

// Read just the header of a plain FictionBook file. Never follow links,
// resolve external entities, or scan the body for publication identities.
func fb2Tags(r io.Reader) collectionTags {
	bad := collectionTags{Unreadable: true}
	d := xml.NewDecoder(io.LimitReader(r, 512<<10))
	var root *xml.StartElement
	for {
		token, err := d.Token()
		if err != nil {
			return bad
		}
		switch el := token.(type) {
		case xml.ProcInst, xml.Comment:
			continue
		case xml.CharData:
			if strings.TrimSpace(strings.TrimPrefix(string(el), "\ufeff")) != "" {
				return bad
			}
		case xml.StartElement:
			if root == nil {
				if el.Name.Local != "FictionBook" {
					return bad
				}
				root = &el
				continue
			}
			if el.Name.Space != root.Name.Space {
				return bad
			}
			if el.Name.Local == "stylesheet" {
				if d.Skip() != nil {
					return bad
				}
				continue
			}
			if el.Name.Local != "description" {
				return bad
			}
			var desc struct {
				Titles  []string `xml:"title-info>book-title"`
				Authors []struct {
					First    string `xml:"first-name"`
					Middle   string `xml:"middle-name"`
					Last     string `xml:"last-name"`
					Nickname string `xml:"nickname"`
				} `xml:"title-info>author"`
				Language  string   `xml:"title-info>lang"`
				Publisher string   `xml:"publish-info>publisher"`
				IDs       []string `xml:"publish-info>isbn"`
			}
			if d.DecodeElement(&desc, &el) != nil || len(desc.Titles) != 1 || tagText(desc.Titles[0]) == "" {
				return bad
			}
			var authors []string
			for _, a := range desc.Authors {
				name := strings.Join(strings.Fields(a.First+" "+a.Middle+" "+a.Last), " ")
				if name == "" {
					name = a.Nickname
				}
				if name = tagText(name); name != "" {
					authors = append(authors, name)
				}
			}
			t := collectionTags{Title: tagText(desc.Titles[0]), Creator: tagText(strings.Join(authors, ", ")), Language: tagText(desc.Language), Publisher: tagText(desc.Publisher)}
			for _, id := range desc.IDs {
				t.isbn(id)
			}
			return t
		default:
			return bad
		}
	}
}
