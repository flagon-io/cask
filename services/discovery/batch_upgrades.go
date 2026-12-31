package discovery

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Resolve every episode in one fresh manager inventory, including both ends
// of a combined release. 12 monitors × 8 episodes fits the 100-item API.
func (s *Service) inspectBatch(ctx context.Context, targets []contract.MonitorTarget) (contract.UpgradeReport, []installedRelease, error) {
	var report contract.UpgradeReport
	if len(targets) < 1 || len(targets) > 12 {
		return report, nil, failure(400, "Select between 1 and 12 videos.")
	}
	if s.catalog == nil || s.roots.library == "" {
		return report, nil, failure(409, "Check the library and import settings.")
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	positions := map[string]int{}
	for i, t := range targets {
		if _, exists := positions[t.ID]; exists || t.ID == "" || t.Revision < 1 {
			return report, nil, failure(400, "Select each monitor once with its current revision.")
		}
		positions[t.ID] = i
	}
	jobs := make([]fulfillmentJob, len(targets))
	media := make([]contract.Media, len(targets))
	eligible := make([]bool, len(targets))
	s.mu.Lock()
	for _, m := range s.state.Monitors {
		if i, ok := positions[m.ID]; ok {
			jobs[i] = s.state.Jobs[m.ID]
			eligible[i] = s.state.canAdopt(jobs[i])
			media[i] = m.Media
		}
	}
	s.mu.Unlock()
	for i, t := range targets {
		if jobs[i].Display.Revision != t.Revision || !eligible[i] {
			return report, nil, failure(412, "A monitor changed. Select the files again.")
		}
	}
	return s.inspectUpgradeFiles(ctx, targets, jobs, media, nil)
}

func (s *Service) inspectUpgradeFiles(ctx context.Context, targets []contract.MonitorTarget, jobs []fulfillmentJob, media []contract.Media, picks []contract.LibraryMovie) (contract.UpgradeReport, []installedRelease, error) {
	var report contract.UpgradeReport
	var q catalog.AvailabilityQuery
	var owner []int
	for i := range targets {
		v := mediaIdentity(media[i])
		for ep := media[i].EpisodeNumber; ep <= max(media[i].EpisodeNumber, media[i].EpisodeEnd); ep++ {
			v.Episode = ep
			q.Items = append(q.Items, v)
			owner = append(owner, i)
		}
	}
	if s.sharedOffline(jobs[0]) {
		return report, nil, failure(409, "Shared storage is offline.")
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true&upgrade=true"
	var matches catalog.AvailabilityResult
	if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", q, &matches) != nil || len(matches.Items) != len(q.Items) {
		return report, nil, failure(503, "Cannot verify connected managers. Try again when they are online.")
	}
	report.Items = make([]contract.UpgradeCandidate, len(targets))
	for i, t := range targets {
		report.Items[i].MonitorTarget = t
	}
	for i, v := range matches.Items {
		if v.MediaIdentity != q.Items[i] {
			return contract.UpgradeReport{}, nil, failure(503, "Unexpected library response. Review the files again.")
		}
		switch v.State {
		case "upgrade_clear":
		case "managed":
			report.Items[owner[i]].Problem = "Already managed by Sonarr or Radarr."
		default:
			report.Items[owner[i]].Problem = "Could not verify exclusive control."
		}
	}
	active := make([]installedRelease, len(targets))
	var wg sync.WaitGroup
	for worker := range min(len(targets), 2) {
		wg.Go(func() {
			for i := worker; i < len(targets); i += 2 {
				row := &report.Items[i]
				if row.Problem != "" {
					continue
				}
				f, a, problem := s.inspectLocal(ctx, row.ID, media[i], jobs[i])
				if problem != "" {
					row.Problem = problem
					continue
				}
				if !f.Verified {
					row.Problem = "The file changed during inspection."
					continue
				}
				// The same series can have multiple picks. Verify every episode
				// in a range against its own catalog result, including the last one.
				if picks != nil {
					pick := picks[i]
					if pick.Episode > 0 && (seriesFolderID(a.File) != row.ID || catalog.PlaybackFileID(a.File.Path, a.File.Size, a.File.Modified) != pick.TrackID) {
						row.Problem = "The episode file changed. Refresh Library and choose the video again."
						continue
					}
					for k, match := range matches.Items {
						if owner[k] != i {
							continue
						}
						if pick.Episode > 0 {
							if match.LocalSeriesID != row.ID {
								row.Problem = "Cannot verify a unique series folder and episode. Check for duplicates in Library."
								break
							}
						} else if match.LocalMovieID != row.ID || match.LocalMovieKey == "" || match.LocalMovieKey != movieFileKey(a.File) {
							row.Problem = "Cannot verify a unique local movie. Refresh Library and check its match."
							break
						}
					}
					if row.Problem != "" {
						continue
					}
				}
				if f.LinkedSeries || f.LinkedMovie {
					for k, match := range matches.Items {
						if picks != nil && owner[k] == i && f.LinkedMovie {
							a.MovieRecoveryProof = match.MovieRecoveryProof
						}
						if owner[k] == i && (f.LinkedSeries && match.LinkedSeriesID != seriesFolderID(a.File) || f.LinkedMovie && (match.LinkedMovieKey == "" || match.LinkedMovieKey != movieFileKey(a.File))) {
							row.Problem = "Cannot verify the linked library item. Review the match in Library."
							break
						}
					}
					if row.Problem != "" {
						continue
					}
				}
				active[i] = a
				row.File = &f
				if f.Quality == "2160p" && picks == nil && !jobs[i].importOnly() && len(jobs[i].Rule.QualityTiers) == 0 {
					row.Problem = "Already at the highest supported resolution."
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return contract.UpgradeReport{}, nil, failure(503, "Inspection timed out. Try a smaller selection.")
	}
	return report, active, nil
}

// Repeat the entire review on confirmation. No job becomes runnable until
// every identity, revision and requested target passes and one commit succeeds.
func (s *Service) adoptBatch(ctx context.Context, in contract.UpgradeBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	targets := make([]contract.MonitorTarget, len(in.Targets))
	for i, t := range in.Targets {
		targets[i] = t.MonitorTarget
	}
	if in.ImportRule != nil {
		if err := s.checkImportUpgrade(ctx, in.ImportRule); err != nil {
			return none, err
		}
	}
	report, active, err := s.inspectBatch(ctx, targets)
	if err != nil {
		return none, err
	}
	for i, t := range in.Targets {
		v := report.Items[i]
		if v.Problem != "" {
			return none, failure(409, v.Problem)
		}
		if err := s.reviewScore(ctx, t.ID, in.ImportRule, t.Target, t.Baseline, v.File, &active[i]); err != nil {
			return none, err
		}
		if v.File == nil || v.File.ID != t.VersionID || v.File.ReplacementStem != t.ReplacementStem || !active[i].File.Matches(s.roots.library) {
			return none, failure(412, "A video changed. Review the selected files again.")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	next.Monitors = slices.Clone(next.Monitors)
	bound := false
	for i, t := range in.Targets {
		j := next.Jobs[t.ID]
		if active[i].ReviewedScore && !active[i].File.Matches(s.roots.library) {
			return none, failure(412, "A video changed. Review the current labels again.")
		}
		if j.Display.Revision != t.Revision {
			return none, failure(412, "Monitor changed. Review the selected files again.")
		}
		j.LinkedMovie = report.Items[i].File.LinkedMovie
		if report.Items[i].File.LinkedSeries {
			j.LinkedSeriesID = seriesFolderID(active[i].File)
		}
		if j.importOnly() {
			bound = true
		}
		if err := next.bindImportUpgrade(t.ID, &j, in.ImportRule, active[i]); err != nil {
			return none, err
		}
		tier, err := adoptionTier(*report.Items[i].File, t.Target, t.InstalledSource, *j.Rule)
		if err != nil {
			return none, err
		}
		active[i].Tier = tier
		if err := next.adoptVersion(t.ID, &j, active[i], t.Target, t.UpgradeScore); err != nil {
			return none, err
		}
		if pattern := report.Items[i].File.DetectedTemplate; pattern != "" {
			next.pinUpgradeTemplate(t.ID, pattern)
		}
		next.Jobs[t.ID] = j
	}
	if !bound && in.ImportRule != nil {
		return none, failure(409, "This selection already has download rules. Review the files again.")
	}
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: len(targets)}, nil
}
