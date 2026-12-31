package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// An assignment fills a missing label. Never override episode codes, edition
// labels, mismatched provider tags or an unrelated season. The parent must
// belong to the torrent itself, not the client's download mapping.
var skipAssignment = regexp.MustCompile(`\b(?:samples?|trailers?|extras?|bonus|featurettes?|deleted scenes|behind the scenes|cd ?[0-9]+|disc ?[0-9]+|part ?[0-9]+|s[0-9]+|e[0-9]+|episode ?[0-9]+|season ?[0-9]+|[0-9]+x[0-9]+|theatrical|extended|director(?:s| s)? cut|final cut|unrated|edition|tmdbid?)\b`)
var assignmentExtra = regexp.MustCompile(`\b(?:samples?|trailers?|extras?|bonus|featurettes?|deleted scenes|behind the scenes)\b`)
var otherSeason = regexp.MustCompile(`^[0-9]+( |$)`)
var assignmentYear = regexp.MustCompile(`\b(?:18|19|20)[0-9]{2}\b`)
var assignmentDate = regexp.MustCompile(`\b((?:19|20)[0-9]{2}) ([01][0-9]) ([0-3][0-9])\b`)

func assignmentSeason(folder string, m contract.Media) (int, bool) {
	parts := delugeSeasonFolder.FindStringSubmatch(folder)
	title := medianame.Words(m.Title)
	if parts == nil || title == "" || parts[1] != title && parts[1] != title+" "+m.Year {
		return 0, false
	}
	n, err := strconv.Atoi(parts[2])
	rest := strings.TrimPrefix(folder, parts[0])
	return n, err == nil && !skipAssignment.MatchString(rest) && !assignmentYear.MatchString(rest) && !otherSeason.MatchString(rest)
}

func assignmentFolder(file string, m contract.Media) (int, bool) {
	folder := path.Base(path.Dir(file))
	if _, ok := medianame.BoxSeason(folder); ok {
		n := delugeSeasonFolderNumber(m, file)
		return n, n > 0
	}
	return assignmentSeason(medianame.Words(folder), m)
}

func assignableFile(m contract.Media, file, relative string) bool {
	if splitMovieFile(m, file) || conflictingDownload(relative, m) || !movieYear.MatchString(m.Year) {
		return false
	}
	if assignmentExtra.MatchString(medianame.Words(path.Dir(path.Dir(file)))) {
		return false
	}
	base := path.Base(file)
	if _, _, labelled, _ := medianame.Episode(base); labelled {
		return false
	}
	folder := medianame.Words(path.Base(path.Dir(file)))
	stem := medianame.Words(strings.TrimSuffix(base, path.Ext(base)))
	title := medianame.Words(m.Title)
	if title == "" || stem == "" {
		return false
	}
	if m.Kind == "series" {
		n, ok := assignmentFolder(file, m)
		if !ok || n != m.SeasonNumber || m.EpisodeEnd != 0 || m.AbsoluteStart != 0 || m.Daily || m.DailyTitle != "" {
			return false
		}
		// A numbered title must agree with the listing. Manual selection
		// is only for videos without such evidence.
		if medianame.SeasonVideoTitle(n, base).Number != 0 {
			return false
		}
		stem = strings.TrimPrefix(stem, title+" ")
		if date := assignmentDate.FindStringSubmatch(stem); date != nil {
			if strings.Join(date[1:], "-") != m.ReleaseDate {
				return false
			}
			stem = strings.Replace(stem, date[0], "", 1)
		}
	} else {
		if !medianame.UnlabelledEdition(relative, m.Title, m.Year) {
			return false
		}
		identity := title + " " + m.Year
		named := strings.HasPrefix(stem+" ", identity+" ")
		if named {
			if m.MovieEdition == "" {
				return false
			}
			stem = strings.TrimPrefix(stem, identity)
		} else if !strings.HasPrefix(folder+" ", identity+" ") {
			return false
		}
		folder = strings.TrimPrefix(folder, identity)
		if skipAssignment.MatchString(folder) || assignmentYear.MatchString(folder) {
			return false
		}
	}
	return !skipAssignment.MatchString(stem) && !assignmentYear.MatchString(stem)
}

func assignmentDigest(values ...any) string {
	data, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

// Persist only the selected identity. A retry still needs the same reviewed
// receipt, and a restore is limited to the original publication's download.
func assignmentIdentity(m contract.Media, ep contract.Episode) string {
	return assignmentDigest(m.Kind, m.TMDBID, m.Title, m.Year, m.MovieEdition, m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate, ep.ProviderID, ep.Name, ep.AirDate)
}

func (j fulfillmentJob) assignedVideo() (string, *processing.Receipt) {
	if j.ManualIdentity != "" {
		return j.ManualIdentity, j.ManualSource
	}
	if j.Restoring && j.Published != nil && j.Published.ManualIdentity != "" {
		return j.Published.ManualIdentity, &j.Published.Download
	}
	return "", nil
}

func (j fulfillmentJob) videoConflict(r contract.Request, file, relative string) string {
	stamp, src := j.assignedVideo()
	if stamp == "" {
		if p := r.Media.PackSpan; j.fromSeasonPack() && p != nil && p.MatchTitles && p.TitleKey != "" && medianame.BoxFileTitle(file).Matches(p.TitleKey, r.Media.EpisodeNumber) && medianame.BoxFileTitle(relative).Matches(p.TitleKey, r.Media.EpisodeNumber) && !conflictingDownload(relative, r.Media) {
			return ""
		}
		return importConflict(r, relative)
	}
	_, title := delugeNamedSeason(r.Media, file, relative)
	_, dated := delugeAirDate(r.Media, file, relative)
	if src == nil || src.Sample == "" || src.Path != relative || title.Key == "" && !dated && looseDelugeName(r.Media, file, relative).Key == "" && !assignableFile(r.Media, file, relative) {
		return "The assigned file or its labels changed. Review the transfer again."
	}
	return ""
}

func (s *Service) verifyAssignment(ctx context.Context, m contract.Media, stamp, file, relative string) bool {
	if m.Kind == "movie" {
		return stamp == assignmentIdentity(m, contract.Episode{})
	}
	season, err := s.season(ctx, m.TMDBID, m.SeasonNumber)
	if err != nil {
		return false
	}
	if d, dated := delugeAirDate(m, file, relative); dated && d.date == m.ReleaseDate && released(m, time.Now()) {
		if ep, ok := d.episode(season, m); ok && ep.Number == m.EpisodeNumber {
			if stamp == delugeDateIdentity(m, ep, false) {
				return true
			}
			if d.season == 0 && stamp == delugeDateIdentity(m, ep, true) {
				seasons := delugeSeasons{{m.TMDBID, m.SeasonNumber}: season}
				found, err := s.datedLineup(ctx, seasons, nil, map[int][]int{}, m, d.date)
				return err == nil && found.Number == m.SeasonNumber
			}
		}
	}
	if _, title := delugeNamedSeason(m, file, relative); title.Key != "" {
		if ep := delugeTitleIndex(season)[title.Key]; ep.Number > 0 && ep.Number == m.EpisodeNumber && ep.AirDate == m.ReleaseDate && released(m, time.Now()) && stamp == delugeTitleIdentity(m, ep) {
			return true
		}
	}
	if label := looseDelugeName(m, file, relative); label.Key != "" {
		seasons := delugeSeasons{{m.TMDBID, m.SeasonNumber}: season}
		found, err := s.looseDelugeEpisode(ctx, seasons, delugeScope{}, m, label)
		ep := found.episode
		return err == nil && found.season == m.SeasonNumber && ep.Number == m.EpisodeNumber && ep.AirDate == m.ReleaseDate && released(m, time.Now()) && stamp == delugeTitleIdentity(m, ep)
	}
	if !assignableFile(m, file, relative) {
		return false
	}
	return slices.ContainsFunc(season.Episodes, func(ep contract.Episode) bool {
		return ep.Number == m.EpisodeNumber && ep.AirDate == m.ReleaseDate && released(m, time.Now()) && stamp == assignmentIdentity(m, ep)
	})
}

func (st state) sourceAssigned(src processing.Receipt) bool {
	for _, item := range st.LocalImports {
		if item.active() && item.Plan.usesSource(src) {
			return true
		}
	}
	return st.transferSourceAssigned(src)
}

func (st state) transferSourceAssigned(src processing.Receipt) bool {
	same := func(p processing.Receipt) bool {
		return p.Inode != 0 && src.Inode == p.Inode && src.Device == p.Device || src.Path == p.Path
	}
	for _, j := range st.Jobs {
		if slices.ContainsFunc(j.MovieSources, same) || j.ManualSource != nil && same(*j.ManualSource) || j.Published != nil && same(j.Published.Download) {
			return true
		}
	}
	return false
}

type assignmentTarget struct {
	option   contract.DelugeAssignmentTarget
	request  contract.Request
	episode  contract.Episode
	identity string
}

func (s *Service) assignmentTargets(ctx context.Context, st delugeScope, cache delugeSeasons, binding, file, relative string, now time.Time) ([]assignmentTarget, error) {
	var targets []assignmentTarget
	add := func(r contract.Request, approval bool, ep contract.Episode) {
		m := r.Media
		id, rev := r.ID, 1
		title := fmt.Sprintf("%s (%s)", m.Title, m.Year)
		if !approval {
			rev = st.Jobs[id].Display.Revision
		}
		if m.Kind == "series" {
			if approval {
				id = delugeEpisodeToken(r.ID, m)
			}
			title += fmt.Sprintf(" S%02dE%02d %s (%s)", m.SeasonNumber, ep.Number, ep.Name, ep.AirDate)
		} else if m.MovieEdition != "" {
			title += " - " + medianame.EditionLabel(m.MovieEdition)
		}
		identity := assignmentIdentity(m, ep)
		token := assignmentDigest(id, rev, r.UpdatedAt, identity)
		targets = append(targets, assignmentTarget{option: contract.DelugeAssignmentTarget{DelugeTarget: contract.DelugeTarget{ID: id, Revision: rev}, Assignment: token, Title: title, ApprovedRequest: approval && st.direct == nil}, request: r, episode: ep, identity: identity})
	}
	check := func(r contract.Request, approval bool) error {
		m := r.Media
		if m.Kind == "movie" {
			if assignableFile(m, file, relative) {
				add(r, approval, contract.Episode{})
			}
			return nil
		}
		n, ok := assignmentFolder(file, m)
		if !ok || approval && st.direct == nil && !seasonRequested(r, n) || !approval && n != m.SeasonNumber {
			return nil
		}
		list, err := s.delugeSeason(ctx, cache, nil, m.TMDBID, n)
		if err != nil {
			return err
		}
		for _, ep := range list.Episodes {
			if !approval && (ep.Number != m.EpisodeNumber || ep.AirDate != m.ReleaseDate) {
				continue
			}
			m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate = n, ep.Number, ep.AirDate
			if !released(m, now) || !assignableFile(m, file, relative) {
				continue
			}
			if st.direct != nil && !st.canAddDirectVideo(m, now) {
				continue
			}
			if approval && st.direct == nil && (!st.untrackedEpisode(r, m) || !validMonitor(monitorRecord{Media: m})) {
				continue
			}
			row := r
			row.Media = m
			add(row, approval, ep)
		}
		return nil
	}
	for _, c := range st.candidates(binding, now) {
		if err := check(c.request, c.newJob); err != nil {
			return nil, err
		}
	}
	return targets, nil
}

// Manual choices are available only in a single Activity transfer review.
// A scan can never auto-select a missing label. Group files with the same
// eligible targets so a whole season needs one list of episode identities.
func (s *Service) assignDeluge(ctx context.Context, st delugeScope, in contract.DelugeTransfer, row acquisition.DelugeSnapshot, review *contract.DelugeImportReview, choices []contract.DelugeImportChoice, known []delugeMatch) ([]delugeMatch, error) {
	file, lookup := row.File, row.Lookup
	videos := file.Videos
	if file.Status == "ready" {
		videos = []acquisition.TorrentVideo{{Name: row.Filename, Path: file.Path, Size: file.Size}}
	}
	now := time.Now().UTC()
	cache := delugeSeasons{}
	groups := map[string]int{}
	var matches []delugeMatch
	total := 0
	for _, v := range videos {
		if ctx.Err() != nil {
			return nil, failure(503, "Transfer inspection timed out.")
		}
		if slices.ContainsFunc(known, func(m delugeMatch) bool {
			return (m.option.EpisodeTitle != "" || m.option.AirDate != "") && m.file.Path == v.Path
		}) {
			continue
		}
		if _, _, labelled, _ := medianame.Episode(path.Base(v.Path)); labelled || v.Name == "" || v.Size < 1 {
			continue
		}
		single := file
		single.Status, single.Path, single.Size, single.Videos = "ready", v.Path, v.Size, nil
		relative, ok := relativeDownload(s.roots.remote, single)
		if !ok {
			continue
		}
		targets, err := s.assignmentTargets(ctx, st, cache, lookup.ClientBinding, v.Path, relative, now)
		if err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			continue
		}
		src, ok := processing.DownloadReceipt(s.roots.downloads, relative, v.Size)
		if !ok || st.sourceAssigned(src) {
			continue
		}
		fileKey := assignmentDigest(in, lookup, single, src)
		if review == nil && !slices.ContainsFunc(choices, func(c contract.DelugeImportChoice) bool { return c.Key == fileKey && c.Assignment != "" }) {
			continue
		}
		local, err := src.InspectStreams(ctx, s.roots.downloads)
		if err != nil || !validQuality(local.Quality) {
			continue
		}
		var options []contract.DelugeAssignmentTarget
		for _, target := range targets {
			opt, r := target.option, target.request
			if !matchesRequestQuality(r.RequestQuality, local.Quality) {
				continue
			}
			j := st.Jobs[r.ID]
			if !opt.ApprovedRequest && st.direct == nil && j.Rule.Rank(local.Quality) < 0 {
				continue
			}
			if review != nil {
				options = append(options, opt)
				continue
			}
			if !slices.ContainsFunc(choices, func(c contract.DelugeImportChoice) bool {
				return c.Key == fileKey && c.Assignment == opt.Assignment && c.ID == opt.ID && c.Revision == opt.Revision
			}) {
				continue
			}
			var episodes []contract.Episode
			if opt.ApprovedRequest || st.direct != nil {
				j.Display.ID, j.Display.Revision = r.ID+"/"+r.UpdatedAt, 1
				if r.Media.Kind == "series" {
					episodes = []contract.Episode{target.episode}
				}
			}
			j.ManualIdentity = target.identity
			match := prepareDeluge(in, row, single, v, local, r, j, opt.ApprovedRequest, st.direct != nil, episodes)
			match.option.Key = fileKey
			match.assignment = opt.Assignment
			matches = append(matches, match)
		}
		if len(options) == 0 {
			continue
		}
		groupKey := assignmentDigest(local.Quality, options)
		idx, found := groups[groupKey]
		if !found {
			total += len(options)
			if total > 2000 {
				return nil, failure(409, "Too many possible assignments. Select the individual episodes in Wanted first.")
			}
			idx = len(review.Assignments)
			groups[groupKey] = idx
			review.Assignments = append(review.Assignments, contract.DelugeAssignmentGroup{Quality: local.Quality, Targets: options})
		}
		group := &review.Assignments[idx]
		group.Files = append(group.Files, contract.DelugeAssignmentFile{Key: fileKey, Name: v.Name, Size: v.Size})
	}
	if ctx.Err() != nil {
		return nil, failure(503, "Transfer inspection timed out.")
	}
	return matches, nil
}
