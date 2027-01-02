package discovery

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// Local intake has its own directory on the existing downloads mount.
// Never enumerate the rest of a client queue or accept a path from HTTP.
const intakeDir = "imports"

func (s *Service) localImportFiles(ctx context.Context) (contract.LocalImportFiles, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	files, _, err := s.scanIntake(ctx)
	if err != nil {
		return files, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	status := map[string]string{}
	for _, item := range s.state.LocalImports {
		status[item.Plan.Choice.SourceKey] = item.Job.Status
	}
	for i, file := range files.Files {
		files.Files[i].LastStatus = status[file.SourceKey]
	}
	return files, nil
}

func (s *Service) scanIntake(ctx context.Context) (contract.LocalImportFiles, map[string]intakeSource, error) {
	out := contract.LocalImportFiles{Shared: s.roots.shared, Files: []contract.LocalImportSource{}}
	unavailable := failure(409, "Create the imports folder under completed downloads and check read access.")
	if s.roots.remote == "" || !processing.RootsAvailable(s.roots.downloads, s.roots.library) {
		return out, nil, failure(409, "Configure completed downloads and a writable library before importing files.")
	}
	root, err := os.OpenRoot(s.roots.downloads)
	if err != nil {
		return out, nil, unavailable
	}
	defer root.Close()
	if st, err := root.Lstat(intakeDir); err != nil || !st.IsDir() {
		return out, nil, unavailable
	}
	sources := map[string]intakeSource{}
	entries := 0
	err = fs.WalkDir(root.FS(), intakeDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return unavailable
		}
		entries++
		if entries > 10000 || strings.Count(name, "/") > 8 {
			return failure(409, "Keep the imports folder within eight levels and 10,000 entries.")
		}
		if strings.HasPrefix(d.Name(), ".") || strings.Contains(name, "\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || medianame.AncillaryVideo(name) {
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".mkv", ".webm", ".mp4", ".m4v":
		default:
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return unavailable
		}
		if !st.Mode().IsRegular() || st.Size() == 0 {
			return nil
		}
		if len(sources) >= 500 || len(name) > 512 {
			return failure(409, "Review up to 500 videos at once with paths up to 512 bytes. Move other files outside imports first.")
		}
		src, ok := processing.DownloadReceipt(s.roots.downloads, filepath.FromSlash(name), st.Size())
		if !ok {
			return unavailable
		}
		key := assignmentDigest(src)
		sources[key] = intakeSource{Source: src}
		season, episode, end, _ := intakeNumbers(path.Base(name))
		out.Files = append(out.Files, contract.LocalImportSource{SourceKey: key, Name: strings.TrimPrefix(name, intakeDir+"/"), Size: src.Size, Season: season, Episode: episode, EpisodeEnd: end})
		return nil
	})
	if err != nil {
		return contract.LocalImportFiles{}, nil, err
	}
	out.Files = groupIntakeDiscs(out.Files, sources)
	return out, sources, nil
}

// Only an explicit consecutive span can claim more than one episode.
func intakeNumbers(name string) (season, first, end int, labelled bool) {
	if span, ok := medianame.Combined(name); ok {
		return span.Season, span.First, span.Last, true
	}
	season, first, labelled, _ = medianame.Episode(name)
	return season, first, 0, labelled
}

type intakeEpisodes []contract.Episode

func (eps intakeEpisodes) title() string {
	if len(eps) == 0 {
		return ""
	}
	if len(eps) == 1 {
		return eps[0].Name
	}
	names := make([]string, len(eps))
	for i, ep := range eps {
		names[i] = strings.TrimSpace(fmt.Sprintf("E%02d %s", ep.Number, ep.Name))
	}
	return strings.Join(names, " / ")
}

// Keep existing movie and single-episode reviews valid across upgrades.
// ProviderID is excluded from JSON, so include it via assignmentIdentity.
func (eps intakeEpisodes) identity(m contract.Media) string {
	if len(eps) == 0 {
		return assignmentIdentity(m, contract.Episode{})
	}
	if len(eps) == 1 {
		return assignmentIdentity(m, eps[0])
	}
	stamps := make([]string, len(eps))
	for i, ep := range eps {
		m.EpisodeNumber = ep.Number
		stamps[i] = assignmentIdentity(m, ep)
	}
	return assignmentDigest(m.EpisodeEnd, stamps)
}

type localPlan struct {
	Media   contract.Media             `json:"media"`
	RetryOf string                     `json:"retry_of,omitempty"`
	Choice  contract.LocalImportChoice `json:"choice"`
	intakeSource
	Identity    string `json:"identity"`
	Destination string `json:"destination"`
	Quality     string `json:"quality"`
	Roots       string `json:"roots"`
}

func (s *Service) intakeRoots() string {
	return assignmentDigest(s.roots.downloads, s.roots.library, s.roots.shared)
}

type intakeTitle struct {
	kind string
	id   int
}

type intakeMetadata struct {
	titles  map[intakeTitle]contract.Media
	seasons delugeSeasons
}

func (s *Service) intakeTarget(ctx context.Context, cache *intakeMetadata, choice contract.LocalImportChoice, src intakeSource) (contract.Media, intakeEpisodes, error) {
	var m contract.Media
	var ep intakeEpisodes
	conflict := failure(409, "Check the title, episode number, filename and release date.")
	if len(src.Parts) != choice.PartCount || len(src.Parts) > 0 && choice.Kind != "movie" {
		return m, ep, failure(409, "Confirm every part as one movie.")
	}
	if !validKind(choice.Kind) || !medianame.ValidEdition(choice.Kind, choice.MovieEdition) || choice.TMDBID < 1 || choice.TMDBID > 2147483647 ||
		choice.Season < 0 || choice.Season > 999 || choice.Episode < 0 || choice.Episode > 9999 ||
		choice.Kind == "movie" && (choice.Season != 0 || choice.Episode != 0 || choice.EpisodeEnd != 0) || choice.Kind == "series" && choice.Episode == 0 {
		return m, ep, failure(400, "Choose a movie or an episode with a valid season and episode number.")
	}
	if cache.titles == nil {
		cache.titles = map[intakeTitle]contract.Media{}
		cache.seasons = delugeSeasons{}
	}
	key := intakeTitle{choice.Kind, choice.TMDBID}
	m, ok := cache.titles[key]
	if !ok {
		detail, err := s.provider.detail(ctx, s.token(), choice.Kind, choice.TMDBID)
		if err != nil {
			return m, ep, err
		}
		if detail.Kind != choice.Kind || detail.TMDBID != choice.TMDBID {
			return m, ep, conflict
		}
		m = contract.Media{Kind: detail.Kind, TMDBID: detail.TMDBID, Title: detail.Title, Year: detail.Year, ReleaseDate: detail.ReleaseDate}
		cache.titles[key] = m
	}
	m.MovieEdition = choice.MovieEdition
	rel := src.matchName()
	if len(src.Parts) > 0 {
		label, detected, ok := parseIntakeLabel(rel)
		if !ok || !label.matches(m) || detected.MovieEdition != m.MovieEdition {
			return m, ep, conflict
		}
	}
	if m.Kind == "movie" && !medianame.UnlabelledEdition(rel, m.Title, m.Year) && !medianame.EditionPath(rel, m.Title, m.Year, m.MovieEdition) {
		return m, ep, failure(409, "Check the movie edition and part labels before importing.")
	}
	if conflictingDownload(rel, m) || splitMovieFile(m, rel) {
		return m, ep, conflict
	}
	if m.Kind == "series" {
		season, n, end, labelled := intakeNumbers(path.Base(rel))
		if choice.EpisodeEnd != end || labelled && (season != choice.Season || n != choice.Episode) {
			return m, ep, conflict
		}
		prefix := medianame.EpisodePrefix(downloadTMDB.ReplaceAllString(path.Base(rel), ""))
		title := medianame.Words(m.Title)
		if prefix != "" && prefix != title && prefix != title+" "+m.Year {
			return m, ep, conflict
		}
		if folder, ok := medianame.BoxSeason(path.Base(path.Dir(rel))); ok && folder != choice.Season {
			return m, ep, conflict
		}
		list, err := s.delugeSeason(ctx, cache.seasons, nil, m.TMDBID, choice.Season)
		if err != nil {
			return m, ep, err
		}
		span := medianame.Span{Season: choice.Season, First: choice.Episode, Last: max(choice.Episode, end)}
		ep, m.ReleaseDate = episodeLineup(list, span)
		if len(ep) == 0 {
			return m, ep, conflict
		}
		m.SeasonNumber, m.EpisodeNumber, m.EpisodeEnd = choice.Season, choice.Episode, end
	}
	if !validMonitor(monitorRecord{Media: m}) || !released(m, time.Now().UTC()) {
		return m, ep, conflict
	}
	return m, ep, nil
}

func (p localPlan) movie(shared bool) processing.Movie {
	m := p.Media
	return processing.Movie{ReviewedSource: &p.Source, MovieEdition: m.MovieEdition, AssignedEdition: m.MovieEdition != "" && len(p.Parts) == 0, Title: m.Title, Year: m.Year, TMDBID: m.TMDBID, Season: m.SeasonNumber, Episode: m.EpisodeNumber, EpisodeEnd: m.EpisodeEnd, Path: p.Source.Path, Size: p.Source.Size, Shared: shared, VerifiedQuality: p.Quality}
}

func (s *Service) reviewLocalImports(ctx context.Context, in contract.LocalImportSelection) (contract.LocalImportReview, error) {
	review, _, err := s.planLocalImports(ctx, in)
	return review, err
}

func (s *Service) planLocalImports(ctx context.Context, in contract.LocalImportSelection) (contract.LocalImportReview, []localPlan, error) {
	var none contract.LocalImportReview
	if len(in.Choices) < 1 || len(in.Choices) > 24 {
		return none, nil, failure(400, "Choose one to 24 videos or complete movie sets.")
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	_, sources, err := s.scanIntake(ctx)
	if err != nil {
		return none, nil, err
	}
	s.mu.Lock()
	st := s.state
	s.mu.Unlock()
	var cache intakeMetadata
	var plans []localPlan
	out := contract.LocalImportReview{Shared: s.roots.shared}
	for i, c := range in.Choices {
		src, ok := sources[c.SourceKey]
		if !ok {
			return none, nil, failure(412, "A file changed. Scan the imports folder again.")
		}
		m, ep, err := s.intakeTarget(ctx, &cache, c, src)
		if err != nil {
			return none, nil, err
		}
		if !st.acceptsLocalImport(m, src, "") || s.monitorAvailability(ctx, m, fulfillmentJob{}) != "no_match" {
			return none, nil, failure(409, fmt.Sprintf("File %d conflicts with another import, request, library or manager. Check ownership and connections.", i+1))
		}
		quality := src.quality(ctx, s.roots.downloads)
		if quality == "" {
			return none, nil, failure(409, fmt.Sprintf("Selection %d needs readable videos at one resolution (480p, 576p, 720p, 1080p or 2160p).", i+1))
		}
		p := localPlan{Media: m, Choice: c, intakeSource: src, Identity: ep.identity(m), Quality: quality, Roots: s.intakeRoots()}
		for _, old := range st.LocalImports {
			if !old.active() && old.Plan.Choice.SourceKey == c.SourceKey {
				p.RetryOf = old.Job.ID
			}
		}
		preview, err := src.preview(p.movie(s.roots.shared))
		if err != nil {
			return none, nil, failure(409, "Cannot prepare this library name.")
		}
		p.Destination = preview.Destination
		preview.EpisodeTitle = ep.title()
		for _, other := range plans {
			if sameIntake(other, c, src) || strings.EqualFold(p.Destination, other.Destination) {
				return none, nil, failure(409, "Choose each source and destination only once.")
			}
		}
		plans = append(plans, p)
		out.Items = append(out.Items, preview)
	}
	out.ReviewKey = assignmentDigest(plans)
	return out, plans, nil
}
