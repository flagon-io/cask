package discovery

import (
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func TestImportOnlyUpgradesNeedExplicitSearchRule(t *testing.T) {
	const id = "movie"
	m := movieApproval("request").Media
	st := state{Monitors: []monitorRecord{{ID: id, Media: m}}}
	active := installedRelease{Quality: "720p", File: processing.Receipt{Path: "Film.mkv", Sample: "original"}}
	source := testMovieRule()
	source.CopyToLibrary = true
	source.SourceBinding = source.ClientBinding
	job := fulfillmentJob{Rule: source, Independent: true, ImportMode: "copy", Published: &publication{Library: active.File}, Hash: strings.Repeat("a", 40)}
	updateJob(&job, "imported", "")
	if !job.importOnly() || !st.canAdopt(job) {
		t.Fatal("one-time import unavailable for review")
	}
	if st.adoptVersion(id, &job, active, "1080p", 0) == nil || !job.importOnly() {
		t.Fatal("used queue as an indexer")
	}
	next := testMovieRule()
	next.CopyToLibrary = true
	if err := st.bindImportUpgrade(id, &job, nil, active); err == nil {
		t.Fatal("missing search rule accepted")
	}
	changed := active
	changed.File.Sample = "replacement"
	if err := st.bindImportUpgrade(id, &job, next, changed); err == nil {
		t.Fatal("replaced file accepted")
	}
	st.Routes = map[string]contract.FulfillmentRoute{"movie": {Enabled: true}}
	if err := st.bindImportUpgrade(id, &job, next, active); err == nil {
		t.Fatal("delegation bypassed")
	}
	st.Routes = nil
	st.Requests = []contract.Request{movieApproval("request")}
	if err := st.bindImportUpgrade(id, &job, next, active); err == nil {
		t.Fatal("request bypassed")
	}
	st.Requests = nil
	if err := st.bindImportUpgrade(id, &job, next, active); err != nil {
		t.Fatal(err)
	}
	if err := st.adoptVersion(id, &job, active, "2160p_via_1080p", 0); err != nil {
		t.Fatal(err)
	}
	if job.importOnly() || job.Rule.Quality != "2160p" || job.Rule.Fallback != "1080p" || job.Rule.LastChoice != "720p" || job.Rule.SourceBinding != next.SourceBinding || job.Installed.File != active.File || job.Hash != "" {
		t.Fatal("incorrect upgrade transition")
	}
	if next.Quality != "1080p" || source.SourceBinding != source.ClientBinding {
		t.Fatal("shared or original rule mutated")
	}
	// A batch can also include files with their own existing search rules.
	existing := testMovieRule()
	normal := fulfillmentJob{Independent: true, Rule: existing}
	if err := st.bindImportUpgrade(id, &normal, next, active); err != nil || normal.Rule != existing {
		t.Fatal("existing policy replaced")
	}
}

func TestImportUpgradeRejectsUnusableRule(t *testing.T) {
	s := &Service{}
	rule := testMovieRule()
	if s.checkImportUpgrade(t.Context(), rule) == nil {
		t.Fatal("missing library writes")
	}
	rule.CopyToLibrary = true
	rule.SourceBinding = rule.ClientBinding
	if s.checkImportUpgrade(t.Context(), rule) == nil {
		t.Fatal("used client as source")
	}
	rule.SourceBinding = strings.Repeat("c", 64)
	if s.checkImportUpgrade(t.Context(), rule) == nil {
		t.Fatal("accepted unavailable connections")
	}
}
