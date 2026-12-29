package discovery

import (
	"context"
	"regexp"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var libraryMovieID = regexp.MustCompile("^cask:library:[a-f0-9]{64}$")

type libraryReview struct {
	report  contract.LibraryUpgradeReport
	records []monitorRecord
	active  []installedRelease
}

func (st state) libraryUpgradeConflict(m contract.Media) string {
	switch {
	case getRoute(st, "movie").Enabled:
		return "Movie delegation is enabled. Review the movie route first."
	case st.blocks(m):
		return "This movie is blocked."
	case movieStatus(st, m) != "":
		return "This movie has an open household request."
	case monitorsTitle(st, m):
		return "Already monitored. Review upgrades in Wanted."
	}
	return ""
}

func (s *Service) inspectLibraryMovies(ctx context.Context, picks []contract.LibraryMovie) (libraryReview, error) {
	var out libraryReview
	if len(picks) < 1 || len(picks) > 12 {
		return out, failure(400, "Select between 1 and 12 library movies.")
	}
	if s.catalog == nil || s.roots.library == "" {
		return out, failure(409, "Check the library and import settings.")
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	seen, ids := map[int]bool{}, map[string]bool{}
	targets := make([]contract.MonitorTarget, len(picks))
	jobs := make([]fulfillmentJob, len(picks))
	media := make([]contract.Media, len(picks))
	for i, p := range picks {
		if !libraryMovieID.MatchString(p.ItemID) || p.TMDBID < 1 || p.TMDBID > 2147483647 || !medianame.ValidEdition("movie", p.MovieEdition) || seen[p.TMDBID] || ids[p.ItemID] {
			return out, failure(400, "Select each matched movie once, with one edition.")
		}
		seen[p.TMDBID], ids[p.ItemID] = true, true
		targets[i].ID = p.ItemID
		jobs[i].Rule = &acquisition.MovieRule{CopyToLibrary: true}
	}

	token := s.token()
	var wg sync.WaitGroup
	errs := make([]error, len(picks))
	for worker := range min(len(picks), 2) {
		wg.Go(func() {
			for i := worker; i < len(picks); i += 2 {
				p := picks[i]
				m, err := s.provider.detail(ctx, token, "movie", p.TMDBID)
				if err != nil {
					errs[i] = err
					return
				}
				if !movieYear.MatchString(m.Year) || m.ReleaseDate == "" || m.ReleaseDate > time.Now().UTC().Format(time.DateOnly) {
					errs[i] = failure(409, "Select released movies with a known premiere date.")
					return
				}
				m.Overview, m.Genres, m.BackdropURL, m.SeasonNumbers = "", nil, "", nil
				m.MovieEdition = p.MovieEdition
				media[i] = m
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return out, err
		}
	}
	files, active, err := s.inspectUpgradeFiles(ctx, targets, jobs, media, true)
	if err != nil {
		return out, err
	}
	out.active = active
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, v := range files.Items {
		m := media[i]
		if v.Problem == "" {
			v.Problem = s.state.libraryUpgradeConflict(m)
		}
		out.report.Items = append(out.report.Items, contract.LibraryUpgradeCandidate{LibraryMovie: picks[i], Title: m.Title, Year: m.Year, File: v.File, Problem: v.Problem})
		out.records = append(out.records, monitorRecord{Media: m})
	}
	return out, nil
}

// A new monitor and its verified baseline must become visible together.
// Otherwise the worker could search for a movie the library already has.
func (s *Service) adoptLibraryMovies(ctx context.Context, in contract.LibraryUpgradeBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if !in.Confirm || !in.Rule.CopyToLibrary || len(in.Targets) < 1 || len(in.Targets) > 12 {
		return none, failure(400, "Confirm replacement for 1 to 12 reviewed movies with library imports enabled.")
	}
	if err := s.checkMonitorRule(ctx, in.Rule); err != nil {
		return none, err
	}
	picks := make([]contract.LibraryMovie, len(in.Targets))
	for i, t := range in.Targets {
		picks[i] = t.LibraryMovie
	}
	review, err := s.inspectLibraryMovies(ctx, picks)
	if err != nil {
		return none, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	for i, v := range review.report.Items {
		if v.Problem != "" {
			return none, failure(409, v.Problem)
		}
		if problem := next.libraryUpgradeConflict(review.records[i].Media); problem != "" {
			return none, failure(409, problem)
		}
		if v.File == nil || v.File.ID != in.Targets[i].VersionID || !review.active[i].File.Matches(s.roots.library) {
			return none, failure(412, "A video changed. Review the selected files again.")
		}
	}
	result, err := appendMonitors(&next, review.records, monitorPolicy{Rule: in.Rule})
	if err != nil {
		return none, err
	}
	if result.Count != len(picks) {
		return none, failure(409, "A movie is already monitored. Review the selection again.")
	}
	for i, t := range in.Targets {
		for _, record := range next.Monitors {
			if !overlapsTitle(record.Media, review.records[i].Media) {
				continue
			}
			id := record.ID
			j := next.Jobs[id]
			updateJob(&j, "available", "Verified existing library movie")
			file := review.report.Items[i].File
			j.LinkedMovie = file.LinkedMovie
			if err := next.adoptVersion(id, &j, review.active[i], t.Target, t.UpgradeScore); err != nil {
				return none, err
			}
			if file.DetectedTemplate != "" {
				next.pinUpgradeTemplate(id, file.DetectedTemplate)
			}
			next.Jobs[id] = j
			break
		}
	}
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return result, nil
}
