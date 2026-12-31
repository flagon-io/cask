package discovery

import (
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (s *Service) scanTitles() acquisition.DelugeScan {
	s.mu.Lock()
	st := s.state
	s.mu.Unlock()
	now := time.Now().UTC()
	titles := map[string][]string{}
	seen := map[[2]string]bool{}
	for _, m := range st.Monitors {
		job := st.Jobs[m.ID]
		if job.Rule == nil {
			continue
		}
		binding := job.Rule.ClientFor(false)
		if !st.acceptsDeluge(contract.Request{Media: m.Media}, job, binding, now) {
			continue
		}
		// A pack title can identify a whole season. Each individual file
		// still needs an exact title and episode or movie-year match.
		for _, name := range []string{m.Media.Title, indexerTitle(m.Media)} {
			title := medianame.Words(name)
			key := [2]string{binding, title}
			if title != "" && !seen[key] {
				seen[key] = true
				titles[binding] = append(titles[binding], title)
			}
		}
	}
	scan := acquisition.DelugeScan{Titles: titles}
	for _, r := range st.Requests {
		if st.acceptsDelugeRequest(r, now) || st.seriesApproval(r) {
			scan.RequestTitles = append(scan.RequestTitles, medianame.Words(r.Media.Title))
		}
	}
	return scan
}

func (s *Service) delugePage(ctx context.Context, in acquisition.DelugeScan) (acquisition.DelugePage, error) {
	var out acquisition.DelugePage
	if s.catalog == nil || s.acquisition == nil || s.roots.remote == "" || !processing.RootsAvailable(s.roots.downloads, s.roots.library) {
		return out, failure(503, "Check the download and library mounts and connected services.")
	}
	if err := s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("deluge-scan"), "POST", in, &out); err != nil {
		if len(in.Selected) > 1 {
			return out, failure(409, "Cannot verify these transfers together. Refresh Deluge and try a smaller selection.")
		}
		return out, failure(409, "Cannot verify completed transfers. Refresh Wanted and check Deluge.")
	}
	return out, nil
}

func (s *Service) reviewWantedDeluge(ctx context.Context, in contract.WantedDelugeScan) (contract.WantedDelugePage, error) {
	out := contract.WantedDelugePage{Options: []contract.WantedDelugeOption{}}
	if in.After != "" && !validBinding.MatchString(in.After) {
		return out, failure(400, "Invalid Deluge page.")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scan := s.scanTitles()
	if len(scan.Titles) == 0 && len(scan.RequestTitles) == 0 {
		return out, nil
	}
	scan.After = in.After
	page, err := s.delugePage(ctx, scan)
	if err != nil {
		return out, err
	}
	out.Next, out.Complete, out.Skipped, out.Truncated, out.Unavailable = page.Next, page.Complete, page.Skipped, page.Truncated, page.Unavailable
	scope := s.delugeSnapshot()
	for _, row := range page.Sources {
		matches, err := s.matchDelugeFiles(ctx, scope, row.ExistingTransfer, row.Snapshot)
		if ctx.Err() != nil {
			return out, failure(503, "Inspection timed out. Review individual transfers in Activity.")
		}
		if err != nil || len(matches) == 0 {
			out.Skipped++
			continue
		}
		for _, match := range matches {
			out.Options = append(out.Options, contract.WantedDelugeOption{DelugeImportOption: match.option, ExistingTransfer: row.ExistingTransfer, Client: row.Client, TransferTitle: row.Title})
		}
	}
	return out, nil
}

func (s *Service) queueWantedDeluge(ctx context.Context, in contract.WantedDelugeBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if !in.Confirm || len(in.Choices) < 1 || len(in.Choices) > 12 {
		return none, failure(400, "Confirm one to twelve reviewed imports.")
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	scan := acquisition.DelugeScan{}
	for _, choice := range in.Choices {
		if choice.Assignment != "" || !ident.ValidV7(choice.ClientID) || !validBinding.MatchString(choice.TransferID) {
			return none, failure(400, "Invalid Deluge transfer.")
		}
		if !slices.Contains(scan.Selected, choice.ExistingTransfer) {
			scan.Selected = append(scan.Selected, choice.ExistingTransfer)
		}
	}
	page, err := s.delugePage(ctx, scan)
	if err != nil {
		return none, err
	}
	byTransfer := map[contract.DelugeTransfer][]delugeMatch{}
	scope := s.delugeSnapshot()
	for _, row := range page.Sources {
		matches, err := s.matchDelugeFiles(ctx, scope, row.ExistingTransfer, row.Snapshot)
		if err != nil {
			return none, err
		}
		byTransfer[row.ExistingTransfer] = matches
	}
	var matches []delugeMatch
	var choices []contract.DelugeImportChoice
	for _, choice := range in.Choices {
		candidates := byTransfer[choice.ExistingTransfer]
		i := slices.IndexFunc(candidates, func(v delugeMatch) bool { return v.option.Key == choice.Key })
		if i < 0 {
			return none, failure(412, "A selected transfer changed. Review the matches again.")
		}
		matches = append(matches, candidates[i])
		choices = append(choices, choice.DelugeImportChoice)
	}
	return s.commitDeluge(ctx, matches, choices)
}
