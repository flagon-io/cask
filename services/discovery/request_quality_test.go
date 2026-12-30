package discovery

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
	notifications "github.com/flagon-io/cask/services/notifications/contract"
)

func TestHouseholdQualityAndPrivacy(t *testing.T) {
	upstream := fixture(t)
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path, upstream.URL)
		if err != nil || s.SetEnvironmentToken("test-secret") != nil {
			t.Fatal("open", err)
		}
		return s
	}
	s := open()
	member, other := actor{"alex", false}, actor{"sam", false}
	in := contract.RequestInput{Kind: "movie", TMDBID: 1, RequestQuality: "4k"}
	_, err := s.create(t.Context(), member, in)
	assertStatus(t, err, 403)
	p := contract.RequestPolicy{MemberDefault: autoApprove, FourKPolicy: requestsDisabled, Grants: []contract.RequestGrant{{Subject: member.subject, Policy: requestsDisabled, FourKPolicy: approvalRequired}}}
	if _, err = s.setRequestPolicy(p); err != nil {
		t.Fatal(err)
	}
	s = open()
	if a, b := s.viewerPolicies(member); a != requestsDisabled || b != approvalRequired {
		t.Fatal(a, b)
	}
	if a, b := s.viewerPolicies(other); a != autoApprove || b != requestsDisabled {
		t.Fatal(a, b)
	}
	_, err = s.create(t.Context(), other, in)
	assertStatus(t, err, 403)
	for _, q := range []string{"", "standard", "bogus"} {
		v := in
		v.RequestQuality = q
		_, err = s.create(t.Context(), member, v)
		assertStatus(t, err, 403)
	}
	rule := testMovieRule()
	rule.Fallback = "2160p"
	s.state.Automation = contract.MovieAutomation{Revision: 1, Rule: rule}
	r, err := s.create(t.Context(), member, in)
	if err != nil || r.Status != "pending" || r.RequestQuality != "4k" || len(s.state.Jobs) != 0 {
		t.Fatal(r, err)
	}
	_, err = s.decide(other, r.ID, "approved")
	assertStatus(t, err, 404)
	for range 2 {
		s = open()
		if _, err = s.decide(actor{"owner", true}, r.ID, "approved"); err != nil {
			t.Fatal(err)
		}
	}
	s = open()
	job := s.state.Jobs[r.ID]
	if len(s.state.Jobs) != 1 || job.Rule.Quality != "2160p" || job.Rule.Fallback != "" || s.state.Automation.Rule.Quality != "1080p" {
		t.Fatal(job.Rule)
	}
	if len(s.list(other, 0, 10).Items) != 0 || len(s.list(member, 0, 10).Items) != 1 || len(s.state.Outbox) != 2 {
		t.Fatal("private request or duplicate event")
	}
	for _, e := range s.state.Outbox {
		if e.Member != notifications.MemberKey(member.subject) {
			t.Fatal("lost notification scope")
		}
	}
}

func TestHouseholdSourceOrderIntersection(t *testing.T) {
	r := testMovieRule()
	r.Quality, r.Fallback, r.LastChoice = "2160p", "1080p", "720p"
	r.QualityTiers = []string{"Remux-2160p", "WEBDL-2160p,WEBDL-1080p", "HDTV-1080p", "HDTV-720p"}
	r.QualityCutoff = 2
	hd, uhd := requestRule(r, "standard"), requestRule(r, "4k")
	if !validRule(hd) || !validRule(uhd) || hd.QualityCutoff != 1 || hd.Quality != "1080p" || hd.Fallback != "720p" || !reflect.DeepEqual(hd.QualityTiers, []string{"WEBDL-1080p", "HDTV-1080p", "HDTV-720p"}) {
		t.Fatal(hd, uhd)
	}
	if uhd.QualityCutoff != 2 || uhd.Fallback != "" || !reflect.DeepEqual(uhd.QualityTiers, []string{"Remux-2160p", "WEBDL-2160p"}) {
		t.Fatal(uhd)
	}
	if requestRule(hd, "4k") != nil || requestRule(uhd, "standard") != nil || requestRule(r, "") != r || len(r.QualityTiers) != 4 {
		t.Fatal("widened or mutated the rule")
	}
}
