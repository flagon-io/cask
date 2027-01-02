package medianame

import "testing"

func TestTitleSpelling(t *testing.T) {
	for _, pair := range [][2]string{
		{"L'été d'Anna", "Lete.dAnna"},
		{"O’Neil & Co.", "ONeil.and.Co"},
		{"Café", "Cafe\u0301"},
		{"Fish&Chips", "Fish And Chips"},
		{"Señor Álvarez", "Senor.Alvarez"},
		{"東京の夜", "東京の夜"},
		{"가을", "가을"},
	} {
		a, b := pair[0], pair[1]
		if TitleWords(a) != TitleWords(b) {
			t.Errorf("failed %q vs %q", a, b)
		}
		const suffix = ".2025.DIRECTOR'S.CUT.1080p.A&B"
		if got := AlignTitle(b+suffix, a); got != a+suffix {
			t.Errorf("changed labels %q", got)
		}
	}
	for _, pair := range [][2]string{
		{"Avenue", "AvenueX"}, {"Heat", "The Heat"}, {"The 100", "The 1000"}, {"Saint John", "SaintJohn"},
		{"A & B", "A or B"}, {"は", "ば"}, {"東京", "京都"}, {"И", "Й"},
	} {
		if TitleWords(pair[0]) == TitleWords(pair[1]) {
			t.Errorf("conflated %q", pair)
		}
		got := AlignTitle(pair[1]+".2025", pair[0])
		if got != pair[1]+".2025" {
			t.Errorf("changed other title %q to %q", pair[1], got)
		}
	}
	if Words("Anna's Café & Co.") != "anna s café co" {
		t.Fatal("changed existing identity normalization")
	}
}
