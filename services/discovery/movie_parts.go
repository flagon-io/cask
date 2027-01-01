package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func splitMovieFile(m contract.Media, name string) bool {
	if m.Kind != "movie" {
		return false
	}
	file := path.Base(name)
	stem := strings.TrimSuffix(file, path.Ext(file))
	_, _, n, _ := medianame.MoviePart(stem)
	return n > 0 && medianame.Words(stem) != medianame.Words(m.Title)
}

// Only offer the entire transfer as one choice. Do not infer completion
// from a subset of its videos or let one disc satisfy a movie request.
func (s *Service) movieSet(ctx context.Context, r contract.Request, j fulfillmentJob, file acquisition.TransferFile) (videoCandidate, bool) {
	if !j.eligibleMovieSet() {
		return videoCandidate{}, false
	}
	set, ok := s.readMovieSet(ctx, r, file, false)
	if !ok || len(j.MovieSources) > 0 && !slices.Equal(j.MovieSources, set.parts) {
		return videoCandidate{}, false
	}
	set.option.Key = movieSetKey(j, file, set.parts, set.option.Parts)
	return set, true
}

func (j fulfillmentJob) eligibleMovieSet() bool {
	return j.eligibleTorrentVideo() && (j.ImportMode == "copy" || !j.Independent && j.conversion() && validBinding.MatchString(j.ClientBinding)) && !j.Upgrade && j.AfterImport == nil && !j.LinkedMovie && j.Published == nil && j.Installed == nil && validQuality(j.Selection.Quality)
}

func (s *Service) readMovieSet(ctx context.Context, r contract.Request, file acquisition.TransferFile, requireTotal bool) (videoCandidate, bool) {
	var none videoCandidate
	n := len(file.Videos)
	if n < 2 || n > 12 || file.Usenet || file.SkippedVideos || file.Status != "ambiguous" || r.Media.Kind != "movie" || r.Media.Year == "" {
		return none, false
	}
	parts := make([]processing.Receipt, n)
	names := make([]string, n)
	seen := map[[2]uint64]bool{}
	var size int64
	var stem, marker, dir string
	for i, v := range file.Videos {
		name := path.Base(v.Path)
		base, family, num, total := medianame.MoviePart(strings.TrimSuffix(name, path.Ext(name)))
		if num < 1 || num > n || (requireTotal || total != 0) && total != n || names[num-1] != "" || v.Name == "" || v.Size <= 0 || v.Size > math.MaxInt64-size || ctx.Err() != nil {
			return none, false
		}
		if i == 0 {
			stem, marker, dir = base, family, path.Dir(v.Path)
		}
		if base != stem || !strings.EqualFold(family, marker) || path.Dir(v.Path) != dir ||
			!strings.HasPrefix(medianame.Words(base)+" ", medianame.Words(r.Media.Title)+" "+r.Media.Year+" ") {
			return none, false
		}
		single := file
		single.Path = v.Path
		relative, ok := relativeDownload(s.roots.remote, single)
		if !ok || conflictingDownload(relative, r.Media) ||
			r.Media.MovieEdition != "" && !medianame.MoviePartEdition(relative, r.Media.Title, r.Media.Year, r.Media.MovieEdition) {
			return none, false
		}
		src, ok := processing.DownloadReceipt(s.roots.downloads, relative, v.Size)
		inode := [2]uint64{src.Device, src.Inode}
		if !ok || src.Inode == 0 || seen[inode] {
			return none, false
		}
		seen[inode] = true
		size += v.Size
		parts[num-1], names[num-1] = src, v.Name
	}
	return videoCandidate{option: contract.TorrentVideoOption{Name: fmt.Sprintf("Movie set (%d parts)", n), Size: size, Parts: names}, parts: parts}, true
}

func movieSetKey(j fulfillmentJob, file acquisition.TransferFile, parts []processing.Receipt, names []string) string {
	data, _ := json.Marshal([]any{"movie-parts", j.Display.ID, j.Hash, j.Selection.ClientID, j.Selection.ClientRevision, j.ClientBinding, file.DownloadMapping, file.Directory, parts, names})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s *Service) setMovie(ctx context.Context, r contract.Request, j fulfillmentJob) (processing.Movie, bool) {
	m := processing.Movie{MovieEdition: r.Media.MovieEdition, Title: r.Media.Title, Year: r.Media.Year, TMDBID: r.Media.TMDBID, Shared: s.roots.shared, VerifiedQuality: j.Selection.Quality, ReserveBytes: libraryFloor(s.reserve(), s.roots.library), FilenameTemplate: j.Display.FilenameTemplate}
	if j.Independent {
		m.FilenameTemplate = r.Media.FilenameTemplate
	}
	languages, ok := s.importLanguages(ctx, r.Media, j.Rule)
	m.RequiredAudioLanguages = languages
	return m, ok
}

func (s *Service) importMovieSet(ctx context.Context, r contract.Request, j fulfillmentJob, parts []processing.Receipt) (bool, error) {
	fail := func(msg string) (bool, error) { return s.saveImport(r.ID, &j, "import_failed", msg) }
	if s.monitorAvailability(ctx, r.Media, j) != "no_match" {
		return fail("Check library ownership before importing the movie set.")
	}
	j.PollErrors = 0
	if ok, err := s.saveImport(r.ID, &j, "importing", "Verifying all movie parts before adding the folder"); err != nil || !ok {
		return ok, err
	}
	m, valid := s.setMovie(ctx, r, j)
	if !valid {
		return fail(missingAudioLanguage)
	}
	if j.conversion() {
		var finish func()
		ctx, finish = s.startMovieConversion(ctx, r.ID, j, &m)
		defer finish()
	}
	var published processing.MovieSet
	m.Set = &published
	m.BeforePublish = func() bool {
		var current acquisition.TransferFile
		if s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("completion"), "POST", importTransfer(r, j), &current) != nil {
			return false
		}
		set, ok := s.movieSet(ctx, r, j, current)
		return ok && set.option.Key == j.VideoKey && s.monitorAvailability(ctx, r.Media, j) == "no_match" && ctx.Err() == nil && (!m.Transcode || s.claimPublication(r.ID, j.Display.Revision))
	}
	switch err := processing.ImportMovieParts(ctx, s.roots.downloads, s.roots.library, m, parts); err {
	case nil:
		if validBinding.MatchString(j.ClientBinding) && published.Valid(parts) {
			j.MovieSources = parts
			j.MovieSet = &published
		}
		s.catalog.invalidateInventory(ctx)
		return s.saveImport(r.ID, &j, "imported", fmt.Sprintf("Imported all %d movie parts. The original files remain in the torrent.", len(parts)))
	case processing.ErrSpace:
		if m.ReserveBytes != 0 {
			return true, s.holdForSpace(r.ID, j, "waiting", capacityLow)
		}
		return fail("Not enough free space for all parts. Free space and retry.")
	case processing.ErrOutputLimit:
		return fail("The converted discs exceed the movie size limit. Retry with a larger limit or keep original quality.")
	case processing.ErrEncode, processing.ErrSubtitleCopy, processing.ErrConversionCheck:
		return fail("Could not convert and verify every disc. Check the encoder and subtitle settings or keep original quality.")
	case processing.ErrExists:
		return fail("The movie folder already exists. No files were replaced.")
	case processing.ErrQuality, processing.ErrAudioLanguage:
		return fail("One or more parts failed the resolution or audio requirements. Check the release.")
	case processing.ErrSource, processing.ErrChanged:
		return fail("Movie parts, transfer or ownership changed. Review the original files before retrying.")
	default:
		return fail("Could not add the complete movie folder. Check storage, permissions and atomic rename support.")
	}
}
