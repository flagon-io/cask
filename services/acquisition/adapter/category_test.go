package adapter

import "testing"

func TestCategoryMapping(t *testing.T) {
	for _, tc := range []struct {
		name      string
		roots     []xmlCategory
		movie, tv int
	}{
		{"Spanish", []xmlCategory{{ID: "27", Name: "  PELÍCULAS "}, {ID: "34", Name: " Series  de TELEVISIÓN "}}, 27, 34},
		{"German", []xmlCategory{{ID: "27", Name: "Filme"}, {ID: "34", Name: "Serien"}}, 27, 34},
		{"French", []xmlCategory{{ID: "27", Name: "Films"}, {ID: "34", Name: "SÉRIES TV"}}, 27, 34},
		{"Chinese", []xmlCategory{{ID: "27", Name: "电影"}, {ID: "34", Name: "電視劇"}}, 27, 34},
		{"mixed aliases", []xmlCategory{{ID: "27", Name: "Filmes"}, {ID: "34", Name: "Movies"}, {ID: "23", Name: "Сериалы"}}, 0, 23},
		{"subsets", []xmlCategory{{ID: "27", Name: "Filme UHD"}, {ID: "34", Name: "Séries Anime"}}, 0, 0},
		{"child ID collision", []xmlCategory{{ID: "27", Name: "映画"}, {ID: "34", Name: "Serie TV", Children: []xmlCategory{{ID: "27", Name: "HD"}}}}, 0, 34},
		{"standard", []xmlCategory{{ID: "2000", Name: "Movies"}, {ID: "5000", Name: "TV"}}, 2000, 5000},
		{"ambiguous", []xmlCategory{{ID: "2000", Name: "Movies"}, {ID: "601", Name: "Film"}, {ID: "5001", Name: "TV Series"}}, 0, 5001},
		{"contradictory", []xmlCategory{{ID: "5000", Name: "Films"}, {ID: "2000", Name: "TV"}}, 0, 0},
		{"children", []xmlCategory{{ID: "22", Name: "Other", Children: []xmlCategory{{ID: "5000", Name: "TV"}}}, {ID: "12", Name: "Movies HD"}}, 0, 0},
		{"duplicate id", []xmlCategory{{ID: "431", Name: "Movies"}, {ID: "431", Name: "TV"}}, 0, 0},
		{"bounds", []xmlCategory{{ID: "0", Name: "Movies"}, {ID: "10000000", Name: "TV"}}, 0, 0},
	} {
		if got := mapCategories(tc.roots); got.Movie != tc.movie || got.Series != tc.tv {
			t.Fatal(tc.name, got)
		}
	}
}
