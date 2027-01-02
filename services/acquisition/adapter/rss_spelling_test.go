package adapter

import "testing"

func TestRSSSpelling(t *testing.T) {
	items := []Release{{Title: "Rios.Clubhouse.2025"}, {Title: "Rios.Club.and.Boats.2025"}, {Title: "Ríos.Club.&.Boats.2025"}}
	page := FilterRSS(items, "Río's Club & Boats", 1, 0)
	if len(page.Items) != 1 || page.Items[0].Title != items[1].Title || !page.More {
		t.Fatal("first page")
	}
	next := FilterRSS(items, "Río's Club & Boats", 1, page.NextOffset)
	if len(next.Items) != 1 || next.Items[0].Title != items[2].Title || next.More {
		t.Fatal("second page")
	}
}
