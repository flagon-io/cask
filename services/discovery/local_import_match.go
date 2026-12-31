package discovery

import (
	"context"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type intakeLabel struct {
	kind, title, year string
}

var intakeSeasonSuffix = regexp.MustCompile(`^(.+) (?:season ?|s)([0-9]{1,3})$`)
var intakeMovieLabel = regexp.MustCompile(`^(.+) ((?:18|19|20)[0-9]{2})(?:$| (?:480[pi]|576[pi]|720[pi]|1080[pi]|2160[pi]|bluray|blu ray|web|webdl|webrip|hdtv|remux|edition|theatrical|extended|director|directors|final cut|unrated)(?: |$))`)

// Only search a normalized title with evidence of a year or episode code.
// A generic directory beside a bare episode number isn't a series name.
func parseIntakeLabel(relative string) (intakeLabel, contract.LocalImportChoice, bool) {
	var c contract.LocalImportChoice
	var label intakeLabel
	for _, tag := range downloadTMDB.FindAllStringSubmatch(relative, -1) {
		id, err := strconv.Atoi(tag[1] + tag[2])
		if err != nil || id > 2147483647 || c.TMDBID != 0 && c.TMDBID != id {
			return label, c, false
		}
		c.TMDBID = id
	}
	clean := downloadTMDB.ReplaceAllString(strings.TrimPrefix(relative, intakeDir+"/"), "")
	file := path.Base(clean)
	dir := path.Dir(clean)
	parent := medianame.Words(path.Base(dir))
	season, episode, end, numbered := intakeNumbers(path.Base(relative))
	folderSeason, seasonDir := medianame.BoxSeason(parent)
	if numbered {
		if episode == 0 || seasonDir && folderSeason != season {
			return label, c, false
		}
		c.Kind, c.Season, c.Episode, c.EpisodeEnd = "series", season, episode, end
		title := medianame.EpisodePrefix(file)
		if seasonDir {
			parent = medianame.Words(path.Base(path.Dir(dir)))
		} else if parts := intakeSeasonSuffix.FindStringSubmatch(parent); parts != nil {
			n, _ := strconv.Atoi(parts[2])
			if n != season {
				return label, c, false
			}
			parent, seasonDir = parts[1], true
		}
		if title == "" && (seasonDir || movieFileLabel.MatchString(parent)) {
			title = parent
		}
		label = intakeLabel{kind: c.Kind, title: title}
		if parts := movieFileLabel.FindStringSubmatch(title); parts != nil {
			label.title, label.year = parts[1], parts[2]
		}
		if parts := movieFileLabel.FindStringSubmatch(parent); parts != nil {
			if label.title != parts[1] || label.year != "" && label.year != parts[2] {
				return label, c, false
			}
			label.year = parts[2]
		} else if seasonDir && parent != "" && parent != label.title {
			return label, c, false
		}
	} else {
		if seasonDir || intakeSeasonSuffix.MatchString(parent) {
			return label, c, false
		}
		c.Kind = "movie"
		stem := medianame.Words(strings.TrimSuffix(file, path.Ext(file)))
		parts := intakeMovieLabel.FindStringSubmatch(stem)
		folder := intakeMovieLabel.FindStringSubmatch(parent)
		if parts == nil && folder != nil && stem == folder[1] {
			parts = folder
		}
		if parts == nil || folder != nil && (parts[1] != folder[1] || parts[2] != folder[2]) {
			return label, c, false
		}
		label = intakeLabel{c.Kind, parts[1], parts[2]}
		if !medianame.UnlabelledEdition(relative, label.title, label.year) {
			c.MovieEdition = medianame.DetectedEdition(relative, label.title, label.year)
			if c.MovieEdition == "" {
				return label, c, false
			}
		}
	}
	return label, c, label.title != "" && utf8.RuneCountInString(label.title) <= 200
}

func (l intakeLabel) matches(m contract.Media) bool {
	return l.kind == m.Kind && l.title == medianame.Words(m.Title) && (l.year == "" || l.year == m.Year)
}

// Never settle on the first hit. Incomplete searches and remakes with
// indistinguishable labels both require an explicit selection.
func (s *Service) findIntakeTitle(ctx context.Context, l intakeLabel) (int, string) {
	const manual = "Choose a title manually. The search did not identify one exact match."
	id, pages := 0, 1
	for page := 1; page <= pages; page++ {
		hits, err := s.provider.search(ctx, s.token(), l.kind, l.title, page)
		if err != nil {
			return 0, "TMDB search failed. Try again or match manually."
		}
		if hits.TotalPages < page || hits.TotalPages > 3 || page > 1 && hits.TotalPages != pages {
			return 0, manual
		}
		pages = hits.TotalPages
		for _, m := range hits.Items {
			if !l.matches(m) {
				continue
			}
			if id != 0 && id != m.TMDBID {
				return 0, manual
			}
			id = m.TMDBID
		}
	}
	if id == 0 {
		return 0, manual
	}
	return id, ""
}

func (s *Service) matchLocalImports(ctx context.Context, in contract.LocalImportMatchInput) (contract.LocalImportMatches, error) {
	var out contract.LocalImportMatches
	if len(in.SourceKeys) < 1 || len(in.SourceKeys) > 24 {
		return out, failure(400, "Choose one to 24 videos or complete movie sets.")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, sources, err := s.scanIntake(ctx)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, key := range in.SourceKeys {
		if seen[key] {
			return out, failure(400, "Choose each video only once.")
		}
		if _, ok := sources[key]; !ok {
			return out, failure(412, "A file changed. Scan the imports folder again.")
		}
		seen[key] = true
	}
	var cache intakeMetadata
	type result struct {
		id     int
		reason string
	}
	results := map[intakeLabel]result{}
	candidates := map[int]localPlan{}
	for _, key := range in.SourceKeys {
		src := sources[key]
		item := contract.LocalImportSuggestion{SourceKey: key}
		label, c, ok := parseIntakeLabel(src.matchName())
		c.PartCount = len(src.Parts)
		c.SourceKey = key
		if !ok {
			item.Reason = "Check the title, year and episode or edition labels. Match manually."
		} else if c.TMDBID == 0 {
			hit, found := results[label]
			if !found {
				hit.id, hit.reason = s.findIntakeTitle(ctx, label)
				results[label] = hit
			}
			c.TMDBID, item.Reason = hit.id, hit.reason
		}
		if item.Reason == "" {
			m, ep, err := s.intakeTarget(ctx, &cache, c, src)
			if err != nil || !label.matches(m) {
				item.Reason = "Could not verify the title or release. Check TMDB and match manually."
			} else {
				item.Choice, item.Title, item.Year, item.EpisodeTitle = &c, m.Title, m.Year, ep.title()
				candidates[len(out.Items)] = localPlan{Choice: c, intakeSource: src}
			}
		}
		out.Items = append(out.Items, item)
	}
	// Keep every candidate for comparison even after marking a collision.
	for i, a := range candidates {
		for j, b := range candidates {
			if i >= j || !sameIntake(a, b.Choice, b.intakeSource) {
				continue
			}
			const duplicate = "Multiple files share this source or destination. Choose one manually."
			out.Items[i] = contract.LocalImportSuggestion{SourceKey: a.Choice.SourceKey, Reason: duplicate}
			out.Items[j] = contract.LocalImportSuggestion{SourceKey: b.Choice.SourceKey, Reason: duplicate}
		}
	}
	return out, nil
}
