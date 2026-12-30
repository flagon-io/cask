package discovery

import (
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestPackUpgradeWaitsForPeers(t *testing.T) {
	rule := testMovieRule()
	rule.CopyToLibrary = true
	rule.Fallback = "720p"
	rule.ScoreWeb = 25
	rule.QualityTiers = []string{"WEBDL-1080p", "HDTV-720p"}
	source := processing.Receipt{Path: "show/S02E03.mkv", Inode: 12, Sample: strings.Repeat("c", 64)}
	first := fulfillmentJob{Independent: true, Upgrade: true, UpgradeScore: 20, Rule: rule, PackGroup: "pack", PackOwner: "first", SelectedScore: 10, SelectedTier: 2, Hash: strings.Repeat("a", 40), ClientBinding: rule.ClientBinding, ImportMode: "copy", Selection: &acquisition.MovieSelection{Quality: "720p"}, Published: &publication{SeasonPack: true, Library: source, Download: source}}
	first.Display.Status = "imported"
	second := fulfillmentJob{Independent: true, Upgrade: true, UpgradeScore: 20, Rule: rule, PackGroup: "pack"}
	second.Display.Status = "monitoring"
	media := contract.Media{Kind: "series", SeasonNumber: 2, EpisodeNumber: 3, PackSpan: &contract.PackSpan{First: 2, Last: 4, Snapshot: strings.Repeat("b", 64)}}
	s := &Service{state: state{Monitors: []monitorRecord{{ID: "first", Media: media}, {ID: "second", Media: media}}, Jobs: map[string]fulfillmentJob{"first": first, "second": second}}}
	if err := s.startPackUpgradesLocked(); err != nil || s.state.Jobs["first"].Hash != first.Hash || s.state.Jobs["first"].Installed != nil {
		t.Fatal("lost evidence before peer could attach", err)
	}
	usePack(&second, first)
	if second.SelectedTier != 2 || second.SelectedScore != 10 {
		t.Fatal("lost pack score")
	}
	s.state.Jobs["second"] = second
	if err := s.startPackUpgradesLocked(); err != nil {
		t.Fatal(err)
	}
	updated := s.state.Jobs["first"]
	if updated.PackGroup != "" || updated.PackOwner != "" || updated.Hash != "" || updated.Selection != nil || updated.Display.Status != "monitoring" || updated.Installed == nil || updated.Installed.Tier != 2 || updated.Installed.Score != 10 || updated.Published.Fallback == nil || updated.Published.Fallback.Hash != first.Hash {
		t.Fatal("not ready for individual upgrades", updated.Display)
	}
	if peer := s.state.Jobs["second"]; peer.Hash != first.Hash || peer.Display.Status != "waiting" || peer.PackGroup == "" {
		t.Fatal("changed waiting peer")
	}
	r := contract.Request{Media: s.state.Monitors[0].Media}
	if r.Media.PackSpan != nil || s.state.Monitors[1].Media.PackSpan == nil || searchWithRule(r, "1080p", rule).PackFirstSeason != 0 {
		t.Fatal("incorrect multi-season handoff")
	}
	updated.Selection = first.Selection
	if lookup := importTransfer(r, updated); lookup.Season != 0 || lookup.Episode != 0 {
		t.Fatal("new episode download inherited pack lookup")
	}
	updated.queueOriginalRestore()
	if lookup := importTransfer(r, updated); lookup.Season != 2 || lookup.Episode != 3 {
		t.Fatal("restore lost pack coordinates")
	}
}
