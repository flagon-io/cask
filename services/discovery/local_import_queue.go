package discovery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

const intakeHistory = 200

type localImport struct {
	Batch string                  `json:"batch"`
	Plan  localPlan               `json:"plan"`
	Job   contract.LocalImportJob `json:"job"`
}

func (j localImport) active() bool { return j.Job.Status == "queued" || j.Job.Status == "importing" }

func validLocalImports(items []localImport) bool {
	if len(items) > intakeHistory {
		return false
	}
	ids := map[string]bool{}
	for _, item := range items {
		p, j := item.Plan, item.Job
		if !ident.ValidV7(j.ID) || ids[j.ID] || !validBinding.MatchString(item.Batch) ||
			!validBinding.MatchString(p.Identity) || !validBinding.MatchString(p.Roots) ||
			(!item.active() && j.Status != "imported" && j.Status != "failed") {
			return false
		}
		if !validMonitor(monitorRecord{Media: p.Media}) || p.Media.TMDBID != p.Choice.TMDBID ||
			p.Media.Kind != p.Choice.Kind || p.Media.MovieEdition != p.Choice.MovieEdition ||
			p.Media.SeasonNumber != p.Choice.Season || p.Media.EpisodeNumber != p.Choice.Episode || p.Media.EpisodeEnd != p.Choice.EpisodeEnd {
			return false
		}
		preview, err := p.preview(p.movie(strings.HasPrefix(p.Destination, "movies/")))
		if !p.valid(p.Choice) || err != nil || preview.Name != j.Name || preview.Size != j.Size || !slices.Equal(preview.Parts, j.Parts) ||
			!validQuality(p.Quality) || j.Quality != p.Quality || j.Destination != p.Destination {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, j.UpdatedAt); err != nil {
			return false
		}
		ids[j.ID] = true
	}
	return true
}

func (p localPlan) usesSource(src processing.Receipt) bool {
	return slices.ContainsFunc(p.receipts(), func(part processing.Receipt) bool {
		return part.Path == src.Path || src.Inode != 0 && src.Device == part.Device && src.Inode == part.Inode
	})
}

func sameIntake(old localPlan, c contract.LocalImportChoice, src intakeSource) bool {
	a := old.Choice
	return slices.ContainsFunc(src.receipts(), old.usesSource) ||
		a.Kind == c.Kind && a.TMDBID == c.TMDBID && a.Season == c.Season &&
			a.Episode <= max(c.Episode, c.EpisodeEnd) && c.Episode <= max(a.Episode, a.EpisodeEnd)
}

func (st state) acceptsLocalImport(m contract.Media, src intakeSource, except string) bool {
	if !st.canAddDirectVideo(m, time.Now().UTC()) || slices.ContainsFunc(src.receipts(), st.transferSourceAssigned) {
		return false
	}
	c := contract.LocalImportChoice{Kind: m.Kind, TMDBID: m.TMDBID, Season: m.SeasonNumber, Episode: m.EpisodeNumber, EpisodeEnd: m.EpisodeEnd}
	for _, v := range st.LocalImports {
		if v.Job.ID != except && v.active() && sameIntake(v.Plan, c, src) {
			return false
		}
	}
	return true
}

func (s *Service) localImportJobs() contract.LocalImportJobs {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.LocalImportJobs{Items: []contract.LocalImportJob{}}
	for _, item := range slices.Backward(s.state.LocalImports) {
		out.Items = append(out.Items, item.Job)
	}
	return out
}

func (st state) hasBatch(key string) bool {
	return slices.ContainsFunc(st.LocalImports, func(item localImport) bool { return item.Batch == key })
}

func (s *Service) queueLocalImports(ctx context.Context, in contract.LocalImportWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if !in.Confirm || !validBinding.MatchString(in.ReviewKey) {
		return none, failure(400, "Confirm the reviewed destinations.")
	}
	batch := assignmentDigest(in)
	ok := contract.MonitorResult{Count: len(in.Choices)}
	s.mu.Lock()
	replay := s.state.hasBatch(batch)
	s.mu.Unlock()
	if replay {
		return ok, nil
	}
	review, plans, err := s.planLocalImports(ctx, in.LocalImportSelection)
	if err != nil {
		return none, err
	}
	if review.ReviewKey != in.ReviewKey {
		return none, failure(412, "This review changed. Check the files and destinations again.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if next.hasBatch(batch) {
		return ok, nil
	}
	if ctx.Err() != nil {
		return none, ctx.Err()
	}
	next.LocalImports = slices.Clone(next.LocalImports)
	for len(next.LocalImports)+len(plans) > intakeHistory {
		idx := slices.IndexFunc(next.LocalImports, func(v localImport) bool { return !v.active() })
		if idx < 0 {
			return none, failure(409, "The local import queue is full.")
		}
		next.LocalImports = slices.Delete(next.LocalImports, idx, idx+1)
	}
	for i, p := range plans {
		if !next.acceptsLocalImport(p.Media, p.intakeSource, "") {
			return none, failure(412, "Another job or request claimed this title or file.")
		}
		id, err := ident.NewV7()
		if err != nil {
			return none, failure(503, "Cannot assign an import ID.")
		}
		job := contract.LocalImportJob{LocalImportPreview: review.Items[i], ID: id, Status: "queued", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		next.LocalImports = append(next.LocalImports, localImport{Batch: batch, Plan: p, Job: job})
	}
	return ok, s.commit(next)
}

func (s *Service) saveLocalStatus(index int, status, message string) error {
	next := s.state
	next.LocalImports = slices.Clone(next.LocalImports)
	j := &next.LocalImports[index].Job
	j.Status, j.Message, j.UpdatedAt = status, message, time.Now().UTC().Format(time.RFC3339Nano)
	return s.commit(next)
}

// Run in the normal copy worker. A crash after publication must never
// cause a second write or silently claim an existing destination.
func (s *Service) importLocal(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.intakeWriting {
		return false, nil
	}
	i := slices.IndexFunc(s.state.LocalImports, func(v localImport) bool { return v.active() })
	if i < 0 {
		return false, nil
	}
	item := s.state.LocalImports[i]
	if item.Job.Status == "importing" {
		return true, s.saveLocalStatus(i, "failed", "Interrupted. Check the library before reviewing the source again.")
	}
	reserve := s.state.Reserve
	if hasBudget(reserve) {
		if s.staging != "" {
			return false, nil
		}
		for _, j := range s.state.Jobs {
			if j.Display.Status == "importing" {
				return false, nil
			}
		}
	}
	if err := s.saveLocalStatus(i, "importing", ""); err != nil {
		return false, err
	}
	s.intakeWriting = true
	s.mu.Unlock()
	message := s.publishLocal(ctx, item, reserve)
	s.mu.Lock()
	s.intakeWriting = false
	i = slices.IndexFunc(s.state.LocalImports, func(v localImport) bool { return v.Job.ID == item.Job.ID })
	if i < 0 {
		return false, failure(409, "Missing local job.")
	}
	if message != "" {
		return true, s.saveLocalStatus(i, "failed", message)
	}
	return true, s.saveLocalStatus(i, "imported", "")
}

func (s *Service) publishLocal(ctx context.Context, item localImport, reserve contract.ReserveSettings) string {
	p := item.Plan
	const changed = "The source, mount, metadata or ownership changed. Review the file again."
	if p.Roots != s.intakeRoots() || !processing.RootsAvailable(s.roots.downloads, s.roots.library) {
		return changed
	}
	movie := p.movie(s.roots.shared)
	preview, err := p.preview(movie)
	if err != nil || preview.Destination != p.Destination || !slices.Equal(preview.Parts, item.Job.Parts) {
		return changed
	}
	movie.ReserveBytes = libraryFloor(reserve, s.roots.library)
	var folder uint64
	movie.MovieFolderInode = &folder
	movie.BeforePublish = func() bool {
		check, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		m, ep, err := s.intakeTarget(check, &intakeMetadata{}, p.Choice, p.intakeSource)
		if err != nil || ep.identity(p.Media) != p.Identity || ep.identity(m) != p.Identity ||
			s.monitorAvailability(check, m, fulfillmentJob{}) != "no_match" || !p.current(s.roots.downloads) {
			return false
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return check.Err() == nil && s.state.Reserve == reserve && s.state.acceptsLocalImport(m, p.intakeSource, item.Job.ID)
	}
	if !movie.BeforePublish() {
		return changed
	}
	if len(p.Parts) > 0 {
		err = processing.ImportMovieParts(ctx, s.roots.downloads, s.roots.library, movie, p.Parts)
	} else {
		err = processing.Import(ctx, s.roots.downloads, s.roots.library, movie)
	}
	switch {
	case err == nil:
		s.catalog.invalidateInventory(ctx)
		return ""
	case errors.Is(err, processing.ErrSpace):
		return "Check free space and the storage reserve."
	case errors.Is(err, processing.ErrExists):
		return "Destination already exists. Check the library."
	case errors.Is(err, processing.ErrLink), errors.Is(err, processing.ErrLinkDenied):
		return "Check hardlink permissions and shared storage."
	case errors.Is(err, processing.ErrOutput):
		return "Check library permissions and free space."
	default:
		return changed
	}
}
