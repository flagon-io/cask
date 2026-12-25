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

func TestProfileBatchIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	rule := testMovieRule()
	rule.CopyToLibrary = true
	show := contract.Media{Kind: "series", Year: "2025", Title: "Test", TMDBID: 12, SeasonNumber: 2, EpisodeNumber: 1, ReleaseDate: "2099-01-01"}
	in := contract.MonitorInput{Episodes: []int{1}, Rule: *rule, AutoReplace: true}
	if err := followSeason(&s.state, show, in); err != nil {
		t.Fatal(err)
	}
	if _, err := appendMonitors(&s.state, []monitorRecord{{Media: show}, {Media: contract.Media{Title: "Movie", Kind: "movie", TMDBID: 100, Year: "2020", ReleaseDate: "2020-01-01"}}}, policyFor(in)); err != nil {
		t.Fatal(err)
	}
	f := s.state.Following[0]
	p := contract.ReleaseProfile{Name: "Cinema", QualityLimits: rule.QualityLimits}
	p.Quality = "2160p"
	p.Fallback = "1080p"
	p.Codec = "av1"
	profiles, err := s.saveProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{p}}})
	if err != nil {
		t.Fatal(err)
	}
	choice := contract.ProfileChoice{Name: p.Name, Revision: profiles.Revision, Future: true}
	batch := contract.MonitorBatch{Action: "profile", Profile: &choice, Targets: []contract.MonitorTarget{{ID: f.ID, Revision: f.Revision}}}
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 1 {
		t.Fatal(r, err)
	}
	if updated := s.state.Following[0]; updated.Rule.Quality != "2160p" || updated.Revision != f.Revision+1 || !updated.AutoReplace || !updated.Rule.CopyToLibrary {
		t.Fatal("subscription not updated")
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("stale subscription")
	}
	batch.Targets = nil
	for i, m := range s.state.Monitors {
		j := s.state.Jobs[m.ID]
		if !sameRule(j.Rule, rule) {
			t.Fatal("subscription changed existing monitor")
		}
		if i == 0 {
			updateJob(&j, "cancelled", "Paused")
			putJob(&s.state, m.ID, j)
		}
		batch.Targets = append(batch.Targets, contract.MonitorTarget{ID: m.ID, Revision: j.Display.Revision})
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("subscription action took over monitors")
	}
	choice.Future = false
	choice.Revision++
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("stale profile")
	}
	choice.Revision--
	last := batch.Targets[1].ID
	second := s.state.Jobs[last]
	second.PackGroup = "locked"
	putJob(&s.state, last, second)
	if _, err := s.batchMonitors(t.Context(), batch); err == nil || !sameRule(s.state.Jobs[batch.Targets[0].ID].Rule, rule) {
		t.Fatal("partial update")
	}
	second.PackGroup = ""
	putJob(&s.state, last, second)
	if r, err := s.batchMonitors(t.Context(), batch); err != nil || r.Count != 2 {
		t.Fatal(r, err)
	}
	if _, err := s.batchMonitors(t.Context(), batch); err == nil {
		t.Fatal("stale replay")
	}
	profiles.Items = []contract.ReleaseProfile{}
	if _, err := s.saveProfiles(profiles); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range batch.Targets {
		j := s.state.Jobs[target.ID]
		want := *rule
		want.QualityLimits = p.QualityLimits
		if !sameRule(j.Rule, &want) || !j.AutoReplace || i == 0 && j.Display.Status != "cancelled" || i == 1 && j.NextAttempt.Format("2006-01-02") != "2099-01-01" {
			t.Fatal("lost settings", j.Display)
		}
	}
}

func TestQualityHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	s, err := Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	a := contract.ReleaseProfile{Name: "Home", QualityLimits: testMovieRule().QualityLimits}
	b := a
	b.Name = "Office"
	p := contract.QualityProfiles{}
	for n := 1; n <= 23; n++ {
		a.MinSeeders = n
		p.Items = []contract.ReleaseProfile{a, b}
		p.History = []contract.ProfileVersion{{Revision: 999}}
		p, err = s.saveProfiles(p)
		if err != nil || len(p.History) != min(20, n-1) {
			t.Fatal(n, err, len(p.History))
		}
	}
	stale := p
	p.Items = []contract.ReleaseProfile{b}
	p, err = s.saveProfiles(p)
	if err != nil || len(p.History) != 20 || !p.History[0].Deleted || p.History[0].Profile.MinSeeders != 23 || p.History[19].Revision != 4 {
		t.Fatal("retention", err)
	}
	if _, err := s.saveProfiles(stale); err == nil {
		t.Fatal("stale restore succeeded")
	}
	s, err = Open(path, DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	p = s.profiles()
	p.Items = []contract.ReleaseProfile{b, p.History[1].Profile}
	p, err = s.saveProfiles(p)
	if err != nil || p.Revision != 25 || p.Items[1].MinSeeders != 22 || !reflect.DeepEqual(p.Items[0], b) {
		t.Fatal("restore", err)
	}
	p.Items = []contract.ReleaseProfile{b, p.History[0].Profile}
	p, err = s.saveProfiles(p)
	if err != nil || p.History[0].Profile.MinSeeders != 22 || p.History[0].Deleted {
		t.Fatal("undo restore", err)
	}
	same, err := s.saveProfiles(p)
	if err != nil || !reflect.DeepEqual(same, p) {
		t.Fatal("no-op changed history", err)
	}
}

func TestReviewQualityPack(t *testing.T) {
	s, err := Open("", DefaultTMDBURL)
	if err != nil {
		t.Fatal(err)
	}
	local := contract.ReleaseProfile{Name: "Living Room", QualityLimits: testMovieRule().QualityLimits}
	if _, err = s.saveProfiles(contract.QualityProfiles{ProfileList: contract.ProfileList{Items: []contract.ReleaseProfile{local}}}); err != nil {
		t.Fatal(err)
	}
	incoming := local
	incoming.Name = "living room"
	incoming.MinSeeders = 17
	incoming.Formats = []acquisition.FormatRule{{Regex: true, Name: "Source", Labels: "web (dl|rip)", Mode: "score", Points: 10}}
	pack := contract.ProfilePack{Format: "cask.quality.v1", Items: []contract.ReleaseProfile{incoming}}
	report, err := s.reviewProfiles(pack)
	if err != nil || report.Revision != 1 || len(report.Items) != 1 || report.Items[0].Existing != local.Name || report.Items[0].Profile.MinSeeders != 17 {
		t.Fatal(report, err)
	}
	if saved := s.profiles(); saved.Revision != 1 || len(saved.History) > 0 || !reflect.DeepEqual(saved.Items[0], local) {
		t.Fatal("review changed saved settings")
	}
	for _, invalid := range []contract.ProfilePack{{Format: pack.Format}, {Format: "other", Items: pack.Items}, {Format: pack.Format, Items: []contract.ReleaseProfile{local, incoming}}} {
		if _, err := s.reviewProfiles(invalid); err == nil {
			t.Fatal("invalid pack accepted")
		}
	}
	pack.Items[0].Formats[0].Labels = "("
	if _, err := s.reviewProfiles(pack); err == nil {
		t.Fatal("invalid pattern accepted")
	}
}
