package discovery

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestSharedSubtitleProfiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	base := s.subtitleProfiles()
	if base.Items == nil || base.Revision != 0 {
		t.Fatal(base)
	}
	full := contract.SubtitleRequirement{Language: "zh-hant", Kind: "full"}
	forced := contract.SubtitleRequirement{Language: "zh-hant", Kind: "forced"}
	valid := contract.SubtitleProfile{Name: "Family", Rules: []contract.SubtitleRequirement{full, forced}}
	for _, items := range [][]contract.SubtitleProfile{
		nil, {{Name: "Bad", Rules: []contract.SubtitleRequirement{full, full}}},
		{{Name: "Bad", Rules: []contract.SubtitleRequirement{{Language: "xx", Kind: "full"}}}},
		{{Name: "Bad", Rules: []contract.SubtitleRequirement{{Language: "en", Kind: "other"}}}},
		{{Name: "Empty"}}, {valid, {Name: "family", Rules: valid.Rules}},
	} {
		p := base
		p.Items = items
		if _, err := s.saveSubtitleProfiles(p); err == nil {
			t.Fatal("accepted", items)
		}
	}
	base.Items = []contract.SubtitleProfile{valid}
	saved, err := s.saveSubtitleProfiles(base)
	if err != nil || saved.Revision != 1 {
		t.Fatal(saved, err)
	}
	if _, err := s.saveSubtitleProfiles(base); err == nil {
		t.Fatal("stale write")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.subtitleProfiles(), saved) {
		t.Fatal("lost profiles after restart")
	}
	if same, err := s.saveSubtitleProfiles(saved); err != nil || same.Revision != 1 {
		t.Fatal("no-op", same, err)
	}
	saved.Items = []contract.SubtitleProfile{}
	if empty, err := s.saveSubtitleProfiles(saved); err != nil || empty.Revision != 2 || len(s.subtitleProfiles().Items) != 0 {
		t.Fatal("remove", empty, err)
	}
}
