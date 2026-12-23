package catalog

import (
	"github.com/flagon-io/cask/services/catalog/contract"
	"testing"
)

func TestViewerLinks(t *testing.T) {
	src := SourceConfig{ID: "home", Name: "Home", Kind: "jellyfin", URL: "http://internal", APIKey: "secret"}
	if player(src, "server", "7") != nil {
		t.Fatal("private address published")
	}
	for _, bad := range []string{"javascript:alert(1)", "https://secret@host", "//host", "https://host/?token=secret", "https://host/../foo", "https://host/#token"} {
		src.PlayerURL = bad
		if (Config{Sources: []SourceConfig{src}}).Validate() == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	src.PlayerURL = "https://play.test/home/"
	if player(src, "x&bad=1", "7") != nil {
		t.Fatal("untrusted ID accepted")
	}
	second := src
	second.ID = "guest"
	second.Kind = "emby"
	items := []contract.Item{
		{SourceID: "home", Players: player(src, "server", "7"), Kind: "series", TMDBID: 4, TVDBID: 12},
		{SourceID: "guest", Players: player(second, "server2", "8"), Kind: "series", TMDBID: 4, TVDBID: 12},
		{Kind: "series", TMDBID: 4, TVDBID: 12}, {Kind: "movie", TMDBID: 4}, {Kind: "series", TMDBID: 4, TVDBID: 15}, {Kind: "series"},
	}
	cfg := Config{Sources: []SourceConfig{src, second}}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.attachPlayers(t.Context(), cfg, items)
	for i, want := range []int{2, 2, 2, 0, 0, 0} {
		if len(items[i].Players) != want {
			t.Errorf("item %d has %d players", i, len(items[i].Players))
		}
	}
	if items[1].Players[0].SourceID != "guest" || items[0].Players[0].URL != "https://play.test/home/web/index.html#!/details?id=7&context=home&serverId=server" {
		t.Fatal("wrong destination")
	}
}
