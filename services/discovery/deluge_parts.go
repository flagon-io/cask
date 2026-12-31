package discovery

import (
	"context"
	"path"
	"path/filepath"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// A queue watch has no human to notice a missing final disc. Only accept
// it when every filename declares the same total. Manual reviews show the
// entire list and can also confirm contiguous sets without totals.
func (s *Service) delugeMovieSet(ctx context.Context, scope delugeScope, in contract.DelugeTransfer, row acquisition.DelugeSnapshot, c delugeCandidate) (delugeMatch, bool, error) {
	var none delugeMatch
	r := c.request
	if r.Media.Kind != "movie" || len(row.File.Videos) < 2 {
		return none, false, nil
	}
	first := path.Base(row.File.Videos[0].Path)
	if !splitMovieFile(r.Media, first) || !strings.HasPrefix(medianame.Words(first)+" ", c.title+r.Media.Year+" ") {
		return none, false, nil
	}
	// A transfer of a different cut is not an incomplete set for this watch.
	if r.Media.MovieEdition != "" && !medianame.MoviePartEdition(first, r.Media.Title, r.Media.Year, r.Media.MovieEdition) {
		return none, false, nil
	}
	j := scope.Jobs[r.ID]
	if j.Upgrade || j.AfterImport != nil || j.LinkedMovie {
		return none, false, nil
	}
	set, ok := s.readMovieSet(ctx, r, row.File, scope.automatic)
	if !ok {
		if scope.automatic {
			return none, false, failure(409, "Review the movie part numbers and totals in Find in Deluge.")
		}
		return none, false, nil
	}
	var local processing.LocalFile
	for i, src := range set.parts {
		if scope.sourceAssigned(src) {
			return none, false, nil
		}
		part, err := src.InspectStreams(ctx, s.roots.downloads)
		if err != nil || !validQuality(part.Quality) || i > 0 && local.Quality != part.Quality {
			if scope.automatic {
				return none, false, failure(409, "Verify all movie parts before importing.")
			}
			return none, false, nil
		}
		local = part
	}
	if !matchesRequestQuality(r.RequestQuality, local.Quality) || !c.newJob && j.Rule.Rank(local.Quality) < 0 {
		return none, false, nil
	}
	if c.newJob {
		j.Display.ID = r.ID + "/" + r.UpdatedAt
		j.Display.Revision = 1
	}
	v := acquisition.TorrentVideo{Name: set.option.Name, Size: set.option.Size}
	m := prepareDeluge(in, row, row.File, v, local, r, j, c.newJob, scope.direct != nil, nil)
	m.job.ManualSource = nil
	m.job.MovieSources = set.parts
	m.option.Parts = set.option.Parts
	if r.Media.MovieEdition != "" {
		m.option.Title += " - " + medianame.EditionLabel(r.Media.MovieEdition)
	}
	m.job.VideoKey = movieSetKey(m.job, row.File, set.parts, m.option.Parts)
	m.option.Key = assignmentDigest("deluge-set", m.job.VideoKey, m.option.DelugeTarget, local.Quality)
	return m, true, nil
}

func (j fulfillmentJob) delugeSources() []processing.Receipt {
	if j.ManualSource != nil {
		return []processing.Receipt{*j.ManualSource}
	}
	return j.MovieSources
}

func (j fulfillmentJob) validMovieSources(kind string) bool {
	if kind != "movie" || len(j.MovieSources) < 2 || len(j.MovieSources) > 12 || j.VideoKey == "" || !j.eligibleMovieSet() || j.PackGroup != "" || !validBinding.MatchString(j.ClientBinding) {
		return false
	}
	paths := map[string]bool{}
	seen := map[[2]uint64]bool{}
	for _, p := range j.MovieSources {
		id := [2]uint64{p.Device, p.Inode}
		if p.Inode == 0 || seen[id] || paths[p.Path] || !filepath.IsLocal(p.Path) || filepath.Clean(p.Path) != p.Path || p.Size <= 0 || !validBinding.MatchString(p.Sample) {
			return false
		}
		paths[p.Path], seen[id] = true, true
	}
	return true
}
