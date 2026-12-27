package medianame

import "testing"

func TestAbsolute(t *testing.T) {
	for _, name := range []string{"[Fans] A Show - 015v2 [1080p WEB]", "A.Show.-.15.mkv", "A Show - 15", "A_Show_-_0015_[1080p]"} {
		title, n, _, ok := Absolute(name)
		if !ok || n != 15 || title != "a show" {
			t.Error(name, title, n)
		}
	}
	for _, name := range []string{"A Show 15 1080p", "A Show - 00", "A Show - 15-16", "A Show - 15 & 16", "A Show - 15.5", "A Show - 15 [Batch]", "A Show - 15 S01E01", "A Show - 15 complete", "A Show - 15 2026.01.15", "A Show - 15 + 16v2", "A Show - 15 OVA", "A Show - 15 sample", "A Show - 15v0", "A Show - 1080p"} {
		if _, _, _, ok := Absolute(name); ok {
			t.Error("ambiguous:", name)
		}
	}
}

func TestAbsoluteBatch(t *testing.T) {
	for _, name := range []string{"[Fans] A Show - 013-015v2 [Batch] [1080p WEB]", "A.Show.-.13-15.Batch.1080p", "A Show - 13 - 15"} {
		title, first, last, _, ok := AbsoluteBatch(name)
		if !ok || title != "a show" || first != 13 || last != 15 {
			t.Error(name, title, first, last)
		}
		if _, _, _, ok := Absolute(name); ok {
			t.Error("also accepted as single", name)
		}
	}
	for _, name := range []string{"Show 13-15", "Show - 13", "Show - 13-13", "Show - 15-13", "Show - 0-15", "Show - 1-251", "Show - 13-15-16", "Show - 13-15 OVA", "Show - 13-15 + 16", "Show - 13-15 S02E03", "Show - 13-15 sample", "Show - 13-15 2025.03.04", "Show - 13-15.5", "Show - 13-15v0"} {
		if _, _, _, _, ok := AbsoluteBatch(name); ok {
			t.Error("accepted", name)
		}
	}
}
