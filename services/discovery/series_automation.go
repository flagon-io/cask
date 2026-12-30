package discovery

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validSeriesAutomation(in contract.SeriesAutomationConfig) bool {
	if !in.Enabled {
		return in.Rule == nil && !in.PreferPacks && !in.AutoReplace && in.ApprovalUpgrades == (contract.ApprovalUpgrades{})
	}
	return in.Rule != nil && (monitorPolicy{Rule: *in.Rule, Upgrade: in.Upgrade, UpgradeScore: in.UpgradeScore, AutoExtension: in.AutoExtension, PreferPacks: in.PreferPacks, AutoReplace: in.AutoReplace}).valid()
}

// This is a default for new subscriptions. Editing it must never rewrite
// the administrator's existing subscriptions or active transfers.
func (s *Service) setSeriesAutomation(ctx context.Context, in contract.SeriesAutomation) (contract.SeriesAutomation, error) {
	var empty contract.SeriesAutomation
	if !validSeriesAutomation(in.SeriesAutomationConfig) {
		return empty, failure(400, "Choose valid series quality settings. Packs, retries and upgrades require imports. Choose a fallback or target score for upgrades.")
	}
	if in.Enabled {
		if err := s.checkMonitorRule(ctx, *in.Rule); err != nil {
			return empty, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.SeriesAutomation
	if current.Revision != in.Revision {
		return empty, failure(412, "Series settings changed. Refresh before saving.")
	}
	if in.Enabled && getRoute(s.state, "series").Enabled {
		return empty, failure(409, "Disable series delegation first")
	}
	if reflect.DeepEqual(current, in) {
		return current, nil
	}
	next := s.state
	in.Revision++
	next.SeriesAutomation = in
	if err := s.commit(next); err != nil {
		return empty, err
	}
	return in, nil
}

// Stage only the approved scope in the request transaction. The existing
// season worker loads episodes after commit, including after a restart.
func attachSeriesApproval(st *state, r contract.Request) error {
	cfg := st.SeriesAutomation
	if getRoute(*st, "series").Enabled || cfg.Rule == nil {
		return failure(409, "Review series automation before approval")
	}
	cfg.Rule = requestRule(cfg.Rule, r.RequestQuality)
	if cfg.Rule == nil {
		return qualityConflict()
	}
	if cfg.Upgrade && !validUpgrade(cfg.Rule, cfg.UpgradeScore) {
		cfg.Upgrade, cfg.AutoExtension, cfg.UpgradeScore = false, false, 0
	}
	m := r.Media
	m.SeasonNumbers = nil
	m.Genres = nil
	m.BackdropURL = ""
	m.SeasonNumber = 0
	if r.Season != nil {
		m.SeasonNumber = *r.Season
	}
	if m.Year != "" && !movieYear.MatchString(m.Year) {
		return failure(409, "Review the series premiere year before approval")
	}
	for _, f := range st.Following {
		if !sameTitle(f.Series, m) {
			continue
		}
		if !f.All && r.Season != nil && f.Series.SeasonNumber != m.SeasonNumber {
			continue
		}
		if f.Sonarr == nil && !f.Paused && f.All == (r.Season == nil) && f.StartAt == nil && f.FromSeason <= 1 {
			if !sameRule(requestRule(&f.Rule, r.RequestQuality), &f.Rule) {
				return qualityConflict()
			}
			// An independent subscription already covers this scope. Do not claim it.
			return nil
		}
		return failure(409, "Review the existing subscription in Wanted before approving this request")
	}
	in := contract.MonitorInput{Kind: "series", FollowSeries: r.Season == nil, FollowSeason: r.Season != nil, Rule: *cfg.Rule, Upgrade: cfg.Upgrade, UpgradeScore: cfg.UpgradeScore, AutoExtension: cfg.AutoExtension, PreferPacks: cfg.PreferPacks && (r.Season == nil || *r.Season > 0), AutoReplace: cfg.AutoReplace}
	if err := followSeason(st, m, in); err != nil {
		return err
	}
	f := &st.Following[len(st.Following)-1]
	f.RequestID = r.ID
	f.Next = time.Now().UTC()
	return nil
}

// Only the monitors created by this approval are paused. Existing independent
// monitors, completed files and confirmed transfers keep their ownership.
func cancelApprovalMonitors(st *state, id string) error {
	st.Following = slices.DeleteFunc(slices.Clone(st.Following), func(f seasonFollow) bool { return f.RequestID == id })
	st.Jobs = maps.Clone(st.Jobs)
	for _, m := range st.Monitors {
		if m.RequestID != id {
			continue
		}
		j := st.Jobs[m.ID]
		switch j.Display.Status {
		case "dispatching":
			return failure(409, "Wait for the current submission before cancelling")
		case "monitoring", "queued":
			j.AutoReplace = false
			j.PackTrial, j.PackTrialSize = "", 0
			updateJob(&j, "cancelled", "Request cancelled. Resume in Wanted to monitor independently.")
			st.Jobs[m.ID] = j
		case "waiting":
			if j.AutoReplace || j.ReplaceStall {
				j.AutoReplace, j.ReplaceStall = false, false
				updateJob(&j, "waiting", "Request cancelled. Finishing the confirmed transfer without replacement searches.")
				st.Jobs[m.ID] = j
			}
		}
	}
	return nil
}
