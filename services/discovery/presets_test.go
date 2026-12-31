package discovery

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestRetainQualityOrder(t *testing.T) {
	local := acquisition.QualityLimits{Quality: "1080p", Fallback: "720p", QualityCutoff: 2, QualityTiers: []string{"WEBDL-1080p", "HDTV-1080p", "HDTV-720p"}}
	dst := acquisition.QualityLimits{Quality: "2160p"}
	if retainFields(&dst, local, []string{"quality_tiers"}) || !retainFields(&dst, local, []string{"quality"}) || !reflect.DeepEqual(local, dst) {
		t.Fatal(dst)
	}
	rule := &acquisition.MovieRule{QualityLimits: dst, CopyToLibrary: true}
	if !validUpgrade(rule, 0) {
		t.Fatal("expected a source upgrade from HDTV-720p")
	}
	rule.QualityTiers = nil
	rule.QualityCutoff = 0
	if !validUpgrade(rule, 0) {
		t.Fatal("resolution upgrades should remain available")
	}
}

func TestLargePresetPack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	pack := contract.ProfilePack{Format: "cask.quality.v1"}
	for i := range 16 {
		profile := contract.ReleaseProfile{Name: "Profile " + strconv.Itoa(i), QualityLimits: testMovieRule().QualityLimits}
		for j := range acquisition.MaxFormats {
			profile.Formats = append(profile.Formats, acquisition.FormatRule{
				Name: "Format " + strconv.Itoa(j), Mode: "score", Points: -10000,
				Conditions: []acquisition.FormatCondition{{Kind: "title", Value: strings.Repeat("a", 90)}, {Kind: "title", Value: strings.Repeat("b", 90)}},
			})
		}
		pack.Items = append(pack.Items, profile)
	}
	data, err := json.Marshal(pack)
	if err != nil || len(data) <= 256<<10 || len(data) > contract.MaxProfileBytes {
		t.Fatal(len(data), err)
	}
	file := filepath.Join(dir, "quality-presets.json")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	review, err := s.reviewPresets()
	if err != nil || len(review.Items) != 16 {
		t.Fatal(err, len(review.Items))
	}
	if _, err := s.saveProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: pack.Items}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, DefaultTMDBURL)
	if err != nil || !reflect.DeepEqual(reopened.profiles().Items, pack.Items) {
		t.Fatal("lost saved profile settings", err)
	}
	// Valid JSON over the size limit must still be rejected.
	if err := os.WriteFile(file, append(data, strings.Repeat(" ", contract.MaxProfileBytes+1-len(data))...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reviewPresets(); err == nil {
		t.Fatal("accepted oversized file")
	}
}

func TestSharedPresets(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "quality-presets.json")
	open := func() *Service {
		s, err := Open(filepath.Join(dir, "state.json"), DefaultTMDBURL)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	if _, err := s.reviewPresets(); err == nil {
		t.Fatal("missing file accepted")
	}
	write := func(raw []byte) {
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, raw := range [][]byte{[]byte("{} {}"), []byte(`{"format":"cask.quality.v1","items":[],"url":"invalid"}`), make([]byte, contract.MaxProfileBytes+1)} {
		write(raw)
		if _, err := s.reviewPresets(); err == nil {
			t.Fatal("invalid file accepted")
		}
	}
	local := contract.ReleaseProfile{Name: "HD", QualityLimits: testMovieRule().QualityLimits}
	local.Quality = "1080p"
	local.Fallback = "720p"
	local.MinSeeders = 7
	routes := []contract.TagRoute{{Tag: "movies", Profile: "HD"}}
	saved, err := s.saveProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{local}, TagRoutes: &routes}})
	if err != nil {
		t.Fatal(err)
	}
	incoming := local
	incoming.Name = "hd"
	incoming.Quality = "2160p"
	incoming.Fallback = ""
	incoming.MinSeeders = 14
	other := local
	other.Name = "Series"
	publish := func() contract.PresetUpdate {
		raw, err := json.Marshal(contract.ProfilePack{Format: "cask.quality.v1", Items: []contract.ReleaseProfile{incoming, other}})
		if err != nil {
			t.Fatal(err)
		}
		write(raw)
		p, err := s.reviewPresets()
		if err != nil || p.Items[0].Existing != "HD" || len(p.Digest) != 64 {
			t.Fatal("review", err)
		}
		return contract.PresetUpdate{Revision: p.Revision, PresetSync: contract.PresetSync{Digest: p.Digest, Choices: []contract.PresetChoice{{Name: "hd", Keep: []string{"quality", "min_seeders"}}, {Name: "Series"}}}}
	}
	stale := publish()
	incoming.Codec = "av1"
	update := publish()
	for _, bad := range [][]contract.PresetChoice{
		{{Name: "Series"}, {Name: "Series"}}, {{Name: "Series", Keep: []string{"quality"}}}, {{Name: "hd", Keep: []string{"name"}}},
		{{Name: "hd", Keep: []string{"codec", "codec"}}}, {{Name: "Series"}, {Name: "missing"}},
	} {
		in := update
		in.Choices = bad
		if _, err := s.syncPresets(in); err == nil {
			t.Fatal("accepted invalid choice", bad)
		}
	}
	if _, err := s.syncPresets(stale); err == nil || !reflect.DeepEqual(saved, s.profiles()) {
		t.Fatal("partial or stale update")
	}
	got, err := s.syncPresets(update)
	if err != nil || len(got.Items) != 2 || got.Items[0].Name != "HD" || got.Items[0].Quality != "1080p" || got.Items[0].Fallback != "720p" || got.Items[0].MinSeeders != 7 || got.Items[0].Codec != "av1" || len(got.History) != 1 || !reflect.DeepEqual(got.TagRoutes, &routes) {
		t.Fatal(got, err)
	}
	if _, err := s.syncPresets(update); err == nil {
		t.Fatal("stale local revision accepted")
	}
	s = open()
	got = s.profiles()
	if len(got.Overrides) != 1 || got.Overrides[0].Name != "HD" || !reflect.DeepEqual(got.Overrides[0].Keep, []string{"min_seeders", "quality"}) {
		t.Fatal(got.Overrides)
	}
	got.Items = append([]contract.ReleaseProfile{}, got.Items...)
	got.Items[0].MinSeeders = 3
	got.Overrides = nil
	got, err = s.saveProfiles(got)
	if err != nil || len(got.Overrides) != 1 {
		t.Fatal("legacy edit dropped overrides", err)
	}
	incoming.Codec = "h264"
	update = publish()
	update.Choices[0].Keep = got.Overrides[0].Keep
	got, err = s.syncPresets(update)
	if err != nil || got.Items[0].MinSeeders != 3 || got.Items[0].Codec != "h264" {
		t.Fatal("second sync", got, err)
	}
	update = publish()
	if same, err := s.syncPresets(update); err != nil || same.Revision != got.Revision {
		t.Fatal("non-idempotent sync", err)
	}
	update.Choices[0].Keep = nil
	got, err = s.syncPresets(update)
	if err != nil || len(got.Overrides) != 0 || got.Items[0].MinSeeders != 14 || got.Items[0].Quality != "2160p" {
		t.Fatal("remove pins", got, err)
	}
}
