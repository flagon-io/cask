package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var libraryItemID = regexp.MustCompile("^cask:library:[a-f0-9]{64}$")

type libraryReview struct {
	report  contract.LibraryUpgradeReport
	records []monitorRecord
	active  []installedRelease
	folders []uint64
}

func (st state) libraryUpgradeConflict(m contract.Media) string {
	switch {
	case getRoute(st, m.Kind).Enabled:
		return "Delegation is enabled. Review the route for this title first."
	case st.blocks(m):
		return "This title is blocked."
	case movieStatus(st, m) != "":
		return "This title has an open household request."
	case m.Kind == "movie" && monitorsTitle(st, m):
		return "Already monitored. Review upgrades in Wanted."
	case m.Kind == "series":
		for _, f := range st.Following {
			if sameTitle(f.Series, m) && (f.All || f.Series.SeasonNumber == m.SeasonNumber) {
				return "This season is followed. Review upgrades in Wanted."
			}
		}
		for _, v := range st.Monitors {
			other := v.Media
			if sameTitle(other, m) && other.SeasonNumber == m.SeasonNumber && (covers(other, m.EpisodeNumber) || covers(m, other.EpisodeNumber)) {
				return "An episode is already monitored. Review upgrades in Wanted."
			}
		}
	}
	return ""
}

var libraryTrackID = regexp.MustCompile("^[a-f0-9]{64}$")

// Group related files so a season selection uses one provider snapshot.
type librarySeason struct {
	id, number int
}

func libraryEpisode(m contract.Media, season contract.Season, p contract.LibraryMovie) (monitorRecord, string, error) {
	m.SeasonNumber, m.EpisodeNumber, m.EpisodeEnd = p.Season, p.Episode, p.EpisodeEnd
	m.ReleaseDate = ""
	var name string
	var episodes []contract.Episode
	today := time.Now().UTC().Format(time.DateOnly)
	for n := p.Episode; n <= max(p.Episode, p.EpisodeEnd); n++ {
		i := slices.IndexFunc(season.Episodes, func(e contract.Episode) bool { return e.Number == n })
		if i < 0 || season.Episodes[i].AirDate == "" || season.Episodes[i].AirDate > today {
			return monitorRecord{}, "", failure(409, "Select aired episodes that still appear in the provider season.")
		}
		ep := season.Episodes[i]
		m.ReleaseDate = max(m.ReleaseDate, ep.AirDate)
		episodes = append(episodes, ep)
		name = ep.Name
	}
	if len(episodes) > 1 {
		name = fmt.Sprintf("%d episodes in one file", len(episodes))
	}
	// Bind confirmation to the provider's ordered episode identities, including
	// IDs omitted from the public season response.
	snapshot := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%#v:%#v", m, episodes))))
	return monitorRecord{Media: m, EpisodeName: name}, snapshot, nil
}

func (s *Service) inspectLibraryVideos(ctx context.Context, picks []contract.LibraryMovie) (libraryReview, error) {
	var out libraryReview
	if len(picks) < 1 || len(picks) > 12 {
		return out, failure(400, "Select between 1 and 12 library videos.")
	}
	if s.catalog == nil || s.roots.library == "" {
		return out, failure(409, "Check the library and import settings.")
	}
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	seen := map[[3]int]bool{}
	ids := map[string]bool{}
	targets := make([]contract.MonitorTarget, len(picks))
	jobs := make([]fulfillmentJob, len(picks))
	media := make([]contract.Media, len(picks))
	snapshots := make([]string, len(picks))
	out.records = make([]monitorRecord, len(picks))
	token := s.token()
	titles := map[string]func() (contract.Media, error){}
	seasons := map[librarySeason]func() (contract.Season, error){}
	for i, p := range picks {
		if !libraryItemID.MatchString(p.ItemID) || p.TMDBID < 1 || p.TMDBID > 2147483647 {
			return out, failure(400, "Select a matched library title.")
		}
		kind := "movie"
		if p.Episode != 0 {
			kind = "series"
			if p.MovieEdition != "" || !libraryTrackID.MatchString(p.TrackID) || p.Season < 0 || p.Season > 999 || p.Episode < 1 || p.Episode > 9999 || p.EpisodeEnd != 0 && (p.Season == 0 || p.EpisodeEnd <= p.Episode || p.EpisodeEnd > 9999 || p.EpisodeEnd-p.Episode >= 8) {
				return out, failure(400, "Select a numbered episode or one combined video of up to eight regular episodes.")
			}
			key := librarySeason{p.TMDBID, p.Season}
			if seasons[key] == nil {
				seasons[key] = sync.OnceValues(func() (contract.Season, error) { return s.season(ctx, p.TMDBID, p.Season) })
			}
		} else if p.TrackID != "" || p.Season != 0 || p.EpisodeEnd != 0 || !medianame.ValidEdition("movie", p.MovieEdition) {
			return out, failure(400, "Select a movie edition or a numbered episode file.")
		}
		if ids[p.ItemID+p.TrackID] {
			return out, failure(400, "Select each video once.")
		}
		ids[p.ItemID+p.TrackID] = true
		for n := p.Episode; n <= max(p.Episode, p.EpisodeEnd); n++ {
			key := [3]int{p.TMDBID, p.Season, n}
			if seen[key] {
				return out, failure(400, "Select each movie or episode only once.")
			}
			seen[key] = true
		}
		if titles[p.ItemID] == nil {
			titles[p.ItemID] = sync.OnceValues(func() (contract.Media, error) { return s.provider.detail(ctx, token, kind, p.TMDBID) })
		}
		targets[i].ID = p.ItemID
		jobs[i].Rule = &acquisition.MovieRule{CopyToLibrary: true}
	}
	var wg sync.WaitGroup
	errs := make([]error, len(picks))
	for worker := range min(len(picks), 2) {
		wg.Go(func() {
			for i := worker; i < len(picks); i += 2 {
				p := picks[i]
				m, err := titles[p.ItemID]()
				if err != nil {
					errs[i] = err
					return
				}
				if m.TMDBID != p.TMDBID || (m.Kind == "series") != (p.Episode > 0) || !movieYear.MatchString(m.Year) || m.Kind == "movie" && (m.ReleaseDate == "" || m.ReleaseDate > time.Now().UTC().Format(time.DateOnly)) {
					errs[i] = failure(409, "Check the matched title and release date.")
					return
				}
				m.Overview, m.Genres, m.BackdropURL, m.SeasonNumbers = "", nil, "", nil
				m.MovieEdition = p.MovieEdition
				record := monitorRecord{Media: m}
				if p.Episode > 0 {
					season, err := seasons[librarySeason{p.TMDBID, p.Season}]()
					if err != nil {
						errs[i] = err
						return
					}
					record, snapshots[i], err = libraryEpisode(m, season, p)
					if err != nil {
						errs[i] = err
						return
					}
				}
				out.records[i] = record
				media[i] = record.Media
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return out, err
		}
	}
	files, active, err := s.inspectUpgradeFiles(ctx, targets, jobs, media, picks)
	if err != nil {
		return out, err
	}
	out.active = active
	out.folders = make([]uint64, len(active))
	for i, v := range files.Items {
		if v.File != nil {
			out.folders[i] = active[i].File.VerifiedFolder(s.roots.library)
			v.File.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d", v.File.ID+active[i].MovieRecoveryProof, out.folders[i]))))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, v := range files.Items {
		m := media[i]
		if v.Problem == "" {
			v.Problem = s.state.libraryUpgradeConflict(m)
		}
		if v.File != nil && snapshots[i] != "" {
			v.File.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(v.File.ID+snapshots[i])))
		}
		out.report.Items = append(out.report.Items, contract.LibraryUpgradeCandidate{LibraryMovie: picks[i], Title: m.Title, Year: m.Year, File: v.File, Problem: v.Problem})
	}
	return out, nil
}

// Resolve the reviewed source against the rules submitted with this batch.
// A caller supplies neither a tier number nor the stream resolution.
func adoptionTier(file contract.FileVersion, target, origin string, rule acquisition.MovieRule) (int, error) {
	if target != "source_order" {
		if origin != "" || len(rule.QualityTiers) > 0 {
			return 0, failure(409, "Choose source order for every selected video or use resolution targets.")
		}
		return 0, nil
	}
	if file.SourceLabel == "ambiguous" || file.SourceLabel != "" && origin != file.SourceLabel {
		return 0, failure(409, "The selected source conflicts with the reviewed filename.")
	}
	key, res := medianame.QualityKey(origin + "-" + file.Quality)
	if key == "" || res != file.Quality {
		return 0, failure(409, "Confirm the current video source.")
	}
	for i, tier := range rule.QualityTiers {
		if slices.Contains(strings.Split(tier, ","), key) {
			if i < max(1, rule.QualityCutoff) {
				return 0, failure(409, "The current video already meets the source cutoff.")
			}
			return i + 1, nil
		}
	}
	return 0, failure(409, "Include the installed source and resolution in the quality order.")
}

// A new monitor and its verified baseline must become visible together.
// Otherwise the worker could search for a video the library already has.
func (s *Service) adoptLibraryVideos(ctx context.Context, in contract.LibraryUpgradeBatch) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	if !in.Confirm || !in.Rule.CopyToLibrary || len(in.Targets) < 1 || len(in.Targets) > 12 {
		return none, failure(400, "Confirm replacement for 1 to 12 reviewed videos with library imports enabled.")
	}
	recovering := slices.ContainsFunc(in.Targets, func(t contract.LibraryUpgradeChoice) bool { return t.Target == "recover" })
	if err := s.checkMonitorEndpoints(ctx, in.Rule, recovering); err != nil {
		return none, err
	}
	picks := make([]contract.LibraryMovie, len(in.Targets))
	for i, t := range in.Targets {
		picks[i] = t.LibraryMovie
	}
	review, err := s.inspectLibraryVideos(ctx, picks)
	if err != nil {
		return none, err
	}
	for i, t := range in.Targets {
		if err := s.reviewScore(ctx, "", &in.Rule, t.Target, t.Baseline, review.report.Items[i].File, &review.active[i]); err != nil {
			return none, err
		}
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
		if v.File == nil || v.File.ID != in.Targets[i].VersionID || v.File.ReplacementStem != in.Targets[i].ReplacementStem || !review.active[i].File.Matches(s.roots.library) {
			return none, failure(412, "A video changed. Review the selected files again.")
		}
		tier, err := adoptionTier(*v.File, in.Targets[i].Target, in.Targets[i].InstalledSource, in.Rule)
		if err != nil {
			return none, err
		}
		if t := in.Targets[i]; t.Target == "recover" {
			if v.File.LinkedMovie && !validBinding.MatchString(review.active[i].MovieRecoveryProof) {
				return none, failure(409, "Cannot verify the movie match for recovery. Check Catalog and review the file again.")
			}
			if t.UpgradeScore != 0 || review.folders[i] == 0 || review.folders[i] != review.active[i].File.VerifiedFolder(s.roots.library) {
				return none, failure(409, "Recovery requires a verified video in its reviewed location without an upgrade score.")
			}
		}
		review.active[i].Tier = tier
	}
	result, err := appendMonitors(&next, review.records, monitorPolicy{Rule: in.Rule})
	if err != nil {
		return none, err
	}
	if result.Count != len(picks) {
		return none, failure(409, "A video is already monitored. Review the selection again.")
	}
	for i, t := range in.Targets {
		for _, record := range next.Monitors {
			want := review.records[i].Media
			if !overlapsTitle(record.Media, want) || record.Media.SeasonNumber != want.SeasonNumber || record.Media.EpisodeNumber != want.EpisodeNumber || record.Media.EpisodeEnd != want.EpisodeEnd {
				continue
			}
			id := record.ID
			j := next.Jobs[id]
			updateJob(&j, "available", "Verified existing library video")
			file := review.report.Items[i].File
			j.LinkedMovie = file.LinkedMovie
			if file.LinkedSeries {
				j.LinkedSeriesID = seriesFolderID(review.active[i].File)
			}
			if t.Target == "recover" {
				rule := in.Rule
				rule.Quality, rule.Fallback, rule.LastChoice = file.Quality, "", ""
				if !validRule(&rule) {
					return none, failure(409, "Check the release filters for recovery at the current resolution.")
				}
				j.Rule = &rule
				j.Published = &publication{RecoveryOnly: true, MovieRecoveryProof: review.active[i].MovieRecoveryProof, Library: review.active[i].File, MovieFolderInode: review.folders[i], Health: "verified"}
			} else if err := next.adoptVersion(id, &j, review.active[i], t.Target, t.UpgradeScore); err != nil {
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
