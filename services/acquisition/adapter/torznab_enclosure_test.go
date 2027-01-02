package adapter

import "testing"

func TestTorznabEnclosure(t *testing.T) {
	c := Connection{URL: "https://indexer.example/api", Secret: "fixture", InspectPrivateEnclosures: true}
	for _, tc := range []struct {
		raw, kind string
		link      bool
		want      string
	}{
		{"/a.torrent", "", false, "https://indexer.example/a.torrent"},
		{"/get/1?sig=a%2Bb", "application/x-bittorrent; charset=binary", false, "https://indexer.example/get/1?sig=a%2Bb"},
		{"?t=get&id=42", "", true, "https://indexer.example/api?apikey=fixture&id=42&t=get"},
		{"?t=get&id=42&more=1", "", true, ""},
		{"?t=get&id=42&id=43", "", true, ""},
		{"/other?t=get&id=42", "", true, ""},
		{"/a.torrent", "", true, ""},
		{"/a.torrent", "text/html", false, ""},
		{"/details", "", false, ""},
		{"//elsewhere.example/a.torrent", "application/x-bittorrent", false, ""},
		{"http://indexer.example/a.torrent", "", false, ""},
	} {
		var r xmlRelease
		if tc.link {
			r.Link = tc.raw
		} else {
			r.Enclosure.URL = tc.raw
			r.Enclosure.Type = tc.kind
		}
		if got := releaseURL(c, torznabEnclosure(c, r, 123)); got != tc.want {
			t.Errorf("%s: unexpected release endpoint", tc.raw)
		}
	}
	var r xmlRelease
	r.Enclosure.URL = "/a.torrent"
	for _, a := range []xmlAttr{{Name: "infohash", Value: "invalid"}, {Name: "magneturl", Value: "invalid"}, {Name: "size", Value: "122"}} {
		r.Attrs = []xmlAttr{a}
		if torznabEnclosure(c, r, 123) != "" {
			t.Error("conflicting attribute", a.Name)
		}
	}
	r.Attrs = nil
	c.InspectPrivateEnclosures = false
	if torznabEnclosure(c, r, 123) != "" {
		t.Error("disabled inspection")
	}
}
