package discovery

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestProfileSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.profiles(); got.Items == nil || len(got.Items) != 0 || got.Revision != 0 {
		t.Fatal(got)
	}
	profile := contract.ReleaseProfile{Name: "HD", QualityLimits: testMovieRule().QualityLimits}
	profile.Fallback = "720p"
	profile.LastChoice = "2160p"
	profile.Codec = "av1"
	profile.Formats = []acquisition.FormatRule{{Mode: "score", Name: "Disc", Labels: "Remux", Points: 50}}
	p := contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{profile}}}
	for _, change := range []func(*contract.ReleaseProfile){
		func(v *contract.ReleaseProfile) { v.Fallback = "1080p" },
		func(v *contract.ReleaseProfile) { v.Fallback = "" },
		func(v *contract.ReleaseProfile) { v.LastChoice = "720p" },
		func(v *contract.ReleaseProfile) { v.Codec = "unknown" },
		func(v *contract.ReleaseProfile) { v.Name = " HD" },
		func(v *contract.ReleaseProfile) { v.Name = strings.Repeat("x", 41) },
		func(v *contract.ReleaseProfile) { v.Name = "a\nb" },
		func(v *contract.ReleaseProfile) { v.MaxGiB = 0 },
	} {
		item := profile
		change(&item)
		if validProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{item}}}) {
			t.Fatal("accepted invalid profile", item)
		}
	}
	other := profile
	other.Name = "hd"
	if validProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{profile, other}}}) {
		t.Fatal("duplicate name")
	}
	first, err := s.saveProfiles(p)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	if _, err = s.saveProfiles(p); err == nil {
		t.Fatal("stale profile update")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	got := s.profiles()
	if got.Revision != 1 || len(got.Items) != 1 || !reflect.DeepEqual(got.Items[0], profile) {
		t.Fatal(got)
	}
	if res, err := s.saveProfiles(got); err != nil || res.Revision != 1 {
		t.Fatal("idempotence", res, err)
	}
	got.Items = []contract.ReleaseProfile{}
	if res, err := s.saveProfiles(got); err != nil || res.Revision != 2 || len(s.profiles().Items) != 0 {
		t.Fatal("delete", res, err)
	}
}
