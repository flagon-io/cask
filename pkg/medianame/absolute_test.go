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
