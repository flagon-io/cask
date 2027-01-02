package acquisition

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

var unsafeRelease = regexp.MustCompile(`\b(cam|hdcam|camrip|telesync|ts|hd ?ts|telecine|hd ?tc|tc|dvd ?scr(?:eener)?|screener|[0-9]{1,2}x[0-9]{2}|s[0-9]{1,4}(e[0-9]+)*|season|sample)\b`)
var numericRange = regexp.MustCompile(`^[0-9]{1,4}(?: |$)`)
var multiSeasonLabel = regexp.MustCompile(`(?i)[ ._]+(?:S|Seasons?[ ._]+)([0-9]{1,3})(?:[ ._]*[-–—][ ._]*|[ ._]+to[ ._]+)(?:S|Season[ ._]+)?([0-9]{1,3})[ ._]+`)
var compactSeasonRange = regexp.MustCompile(`(?i)^[ ._]+S[0-9]{1,3}[ ._]*[-–—][ ._]*[0-9]`)
var packMarker = regexp.MustCompile(`\b(?:complete|pack)\b`)
var packExtra = regexp.MustCompile(`\b(?:seasons?|to [0-9]+|and [0-9]+|(?:e[0-9]+)+|[0-9]+x[0-9]+|episodes?|specials?|extras?|vol(?:ume)?|part|pt[0-9]*)\b`)
var episodeExtra = regexp.MustCompile(`\b(?:(?:e[0-9]+)+|[0-9]+x[0-9]+|episodes?|pack|complete|specials?|extras?)\b`)

func batchFirst(q contract.MovieSearch) int {
	if q.AbsolutePackStart != 0 {
		return q.AbsolutePackStart
	}
	return q.Absolute - q.Episode + 1
}

func releaseQuery(q contract.MovieSearch) string {
	if q.AbsoluteEnd > 0 {
		return fmt.Sprintf("%s %02d-%02d", q.Title, batchFirst(q), q.AbsoluteEnd)
	}
	if q.Absolute > 0 {
		return fmt.Sprintf("%s %02d", q.Title, q.Absolute)
	}
	if q.AirDate != "" {
		return q.Title + " " + strings.ReplaceAll(q.AirDate, "-", ".")
	}
	if len(q.PackSeasons) > 0 {
		return q.Title + " " + medianame.SeasonListLabel(q.PackSeasons)
	}
	if q.PackFirstSeason > 0 {
		return fmt.Sprintf("%s S%02d-S%02d", q.Title, q.PackFirstSeason, q.PackLastSeason)
	}
	if q.SeasonPack {
		return fmt.Sprintf("%s S%02d", q.Title, q.Season)
	}
	if q.Episode > 0 {
		return fmt.Sprintf("%s S%02dE%02d", q.Title, q.Season, q.Episode)
	}
	return q.Title + " " + q.Year
}

// Change only the outgoing search term. Result matching, release identity
// and submission checks still use the canonical episode coordinates.
func (c savedConnection) indexerQuery(q contract.MovieSearch) string {
	if c.Kind == adapter.TorrentRSS {
		return q.Title
	}
	if q.Absolute == 0 && q.AirDate == "" && !q.SeasonPack && q.EpisodeEnd == 0 && q.Episode > 0 && q.Episode <= 99 && q.Season <= 99 {
		switch c.EpisodeQuery {
		case "1x02":
			return fmt.Sprintf("%s %dx%02d", q.Title, q.Season, q.Episode)
		case "01x02":
			return fmt.Sprintf("%s %02dx%02d", q.Title, q.Season, q.Episode)
		}
	}
	return releaseQuery(q)
}

func validTarget(q contract.MovieSearch) bool {
	if n := q.SeasonEpisodeCount; n != 0 && (!q.SeasonPack || q.PackFirstSeason != 0 || q.Absolute != 0 || n < 2 || n > 9999 || q.Episode > n) {
		return false
	}
	if len(q.BoxTitleKeys) > 0 {
		if len(q.BoxEpisodeCounts) < 2 || len(q.BoxTitleKeys) > 500 {
			return false
		}
		total := 0
		for _, n := range q.BoxEpisodeCounts {
			total += n
		}
		if total != len(q.BoxTitleKeys) {
			return false
		}
	}
	if len(q.BoxEpisodeCounts) > 0 {
		n := q.PackLastSeason - q.PackFirstSeason + 1
		if len(q.PackSeasons) > 0 {
			n = len(q.PackSeasons)
		}
		if q.PackFirstSeason < 1 || q.Rule == nil || !q.Rule.CopyToLibrary || n != len(q.BoxEpisodeCounts) || n > 10 || slices.ContainsFunc(q.BoxEpisodeCounts, func(n int) bool { return n < 1 || n > 9999 }) {
			return false
		}
	}
	if list := q.PackSeasons; len(list) > 0 {
		if !medianame.ValidSeasonList(list) || list[0] != q.PackFirstSeason || list[len(list)-1] != q.PackLastSeason || !slices.Contains(list, q.Season) {
			return false
		}
	}
	if q.PackFirstSeason != 0 || q.PackLastSeason != 0 {
		if !q.SeasonPack || q.PackFirstSeason < 1 || q.PackLastSeason <= q.PackFirstSeason || q.PackLastSeason > 999 || len(q.PackSeasons) == 0 && q.PackLastSeason-q.PackFirstSeason >= 10 || q.Season < q.PackFirstSeason || q.Season > q.PackLastSeason || q.Absolute != 0 || q.AirDate != "" {
			return false
		}
	}
	if q.DailyTitle != "" && (q.AirDate == "" || q.DailyPart != 0 || q.EpisodeEnd != 0 || !medianame.ValidDailyTitle(q.DailyTitle)) {
		return false
	}
	if q.DailyPart != 0 && (q.AirDate == "" || q.DailyPart < 1 || q.DailyPart > 99) {
		return false
	}
	if q.MovieEdition != "" && (q.Episode != 0 || medianame.EditionLabel(q.MovieEdition) == "") {
		return false
	}
	if q.Absolute != 0 && (q.Absolute < 1 || q.SeasonPack && !q.MappedBatch && q.Absolute < q.Episode || q.Absolute > 9999 || q.Season < 1 || q.Episode < 1 || q.SeasonPack != (q.AbsoluteEnd != 0) || q.EpisodeEnd != 0 || q.AirDate != "") {
		return false
	}
	if q.MappedBatch && q.AbsolutePackStart < 1 || q.AbsolutePackStart != 0 && q.AbsoluteEnd == 0 {
		return false
	}
	if q.AbsoluteEnd != 0 {
		first := batchFirst(q)
		if !q.MappedBatch && first < q.Absolute-q.Episode+1 || first > q.Absolute {
			return false
		}
		if !q.SeasonPack || q.Absolute < 1 || q.AbsoluteEnd < q.Absolute || q.AbsoluteEnd <= first || q.AbsoluteEnd > 9999 || q.AbsoluteEnd-first >= 250 {
			return false
		}
	}
	if q.AirDate != "" {
		if _, err := time.Parse(time.DateOnly, q.AirDate); err != nil || q.Season < 1 || q.Episode < 1 || q.SeasonPack || q.EpisodeEnd != 0 && q.DailyPart+q.EpisodeEnd-q.Episode > 99 {
			return false
		}
	}
	if q.EpisodeEnd != 0 && (q.SeasonPack || q.Season < 1 || q.Episode < 1 || q.EpisodeEnd <= q.Episode || q.EpisodeEnd > 9999 || q.EpisodeEnd-q.Episode >= 8) {
		return false
	}
	return (!q.SeasonPack || q.Season > 0 && q.Episode > 0) && yearPattern.MatchString(q.Year) && ((q.Season == 0 && q.Episode == 0) || (q.Season >= 0 && q.Season <= 999 && q.Episode >= 1 && q.Episode <= 9999 && q.TMDBID > 0))
}

var yearPattern = regexp.MustCompile(`^[12][0-9]{3}$`)
var resolutions = regexp.MustCompile(`\b(480|720|1080|2160|4320)[pi]\b`)

func words(s string) string { return medianame.Words(s) }

type candidate struct {
	contract.MovieCandidate
	inspectBox bool
	hash       string
}

var codecLabels = regexp.MustCompile(`\b(?:[hx] ?26[45]|avc|hevc|av1|vp9|xvid|divx|mpeg ?[24])\b`)

func matchesCodec(suffix, want string) bool {
	if want == "" {
		return true
	}
	labels := codecLabels.FindAllString(suffix, -1)
	for _, label := range labels {
		var codec string
		switch strings.ReplaceAll(label, " ", "") {
		case "h264", "x264", "avc":
			codec = "h264"
		case "h265", "x265", "hevc":
			codec = "h265"
		case "av1":
			codec = "av1"
		}
		if codec != want {
			return false
		}
	}
	return len(labels) > 0
}

// A release with no season numbers can only be a provisional match.
// Require a provider ID even on relaxed profiles. The torrent itself must
// prove exact coverage before this release can compete with labelled packs.
func boxLabels(q contract.MovieSearch, normalized string) (string, bool) {
	if len(q.BoxEpisodeCounts) == 0 {
		return "", false
	}
	suffix, ok := strings.CutPrefix(normalized, words(q.Title)+" ")
	if !ok {
		return "", false
	}
	suffix = strings.TrimPrefix(suffix, q.Year+" ")
	if packExtra.MatchString(suffix) || unsafeRelease.MatchString(suffix) || numericRange.MatchString(suffix) {
		return "", false
	}
	for _, prefix := range []string{"complete ", "the complete ", "box set ", "boxset ", "series complete ", "full series ", "collection "} {
		if strings.HasPrefix(suffix, prefix) {
			return suffix, true
		}
	}
	position := resolutions.FindStringIndex(suffix)
	return suffix, position != nil && position[0] == 0
}

func matchMovie(q contract.MovieSearch, c savedConnection, r adapter.Release) (candidate, string) {
	return matchResolvedMovie(q, c, r, nil)
}

func matchResolvedMovie(q contract.MovieSearch, c savedConnection, r adapter.Release, resolve func(adapter.Release) string) (candidate, string) {
	hash := adapter.MagnetHash(r.Magnet)
	pending := resolve != nil && (c.Kind == adapter.TorrentRSS || c.Kind == "torznab" && c.InspectPrivateEnclosures) && r.Protocol == "torrent" && r.TorrentURL != "" && r.InfoHash == ""
	if r.Protocol == "torrent" && r.TorrentURL != "" {
		hash = r.InfoHash
	}
	if r.Protocol == "usenet" && r.NZBURL != "" {
		hash = adapter.OpaqueID(c.binding(), r.NZBURL)
	} else if r.Protocol != "torrent" || hash == "" && !pending {
		return candidate{}, "protocol"
	}
	if reason := rejectMetadata(q, r); reason != "" {
		return candidate{}, reason
	}
	title := adapter.CleanTitle(c.driverConnection(), r.Title)
	if !validTarget(q) {
		return candidate{}, "title"
	}
	normalize := words
	if q.Episode > 0 && !q.SeasonPack && q.EpisodeEnd == 0 {
		normalize = medianame.EpisodeWords
	}
	matchingTitle := medianame.AlignTitle(title, q.Title)
	normalized := normalize(matchingTitle)
	suffix, ok := strings.CutPrefix(normalized, words(releaseQuery(q))+" ")
	labels, inspectBox := boxLabels(q, normalized)
	// Title matching affects file selection even in explicitly numbered packs.
	verifyBox := inspectBox || len(q.BoxTitleKeys) > 0
	if verifyBox {
		if r.TMDBID == 0 {
			return candidate{}, "missing_id"
		}
		if r.Protocol != "torrent" || r.TorrentURL == "" {
			return candidate{}, "protocol"
		}
	}
	if inspectBox {
		suffix, ok = labels, true
	} else if q.AbsoluteEnd > 0 {
		series, first, last, labels, valid := medianame.AbsoluteBatch(title)
		suffix, ok = labels, valid && series == medianame.TitleWords(q.Title) && first == batchFirst(q) && last == q.AbsoluteEnd
	} else if q.Absolute > 0 {
		series, number, labels, valid := medianame.Absolute(title)
		suffix, ok = labels, valid && series == medianame.TitleWords(q.Title) && number == q.Absolute
	} else if q.DailyTitle != "" {
		suffix, ok = medianame.DailyNamed(title, q.Title, q.Year, q.AirDate, q.DailyTitle)
	} else if q.AirDate != "" {
		suffix, ok = medianame.DailyRelease(title, q.Title, q.Year, q.AirDate, q.DailyPart, q.Season, q.Episode, q.EpisodeEnd)
	} else if q.EpisodeEnd > 0 {
		span, valid := medianame.Combined(title)
		if !valid || span.Season != q.Season || span.First != q.Episode || span.Last != q.EpisodeEnd {
			return candidate{}, "format"
		}
		prefix := words(medianame.AlignTitle(span.Prefix, q.Title))
		ok = prefix == words(q.Title) || prefix == words(q.Title)+" "+q.Year
		suffix = words(span.Suffix)
		if episodeExtra.MatchString(suffix) || numericRange.MatchString(suffix) {
			return candidate{}, "format"
		}
	} else if len(q.PackSeasons) > 0 {
		prefix, seasons, labels := medianame.SeasonList(matchingTitle)
		if !slices.Equal(seasons, q.PackSeasons) || packExtra.MatchString(labels) || numericRange.MatchString(labels) {
			return candidate{}, "format"
		}
		suffix = labels
		want := medianame.TitleWords(q.Title)
		ok = prefix == want || prefix == want+" "+q.Year
	} else if q.PackFirstSeason > 0 {
		match := multiSeasonLabel.FindStringSubmatchIndex(title)
		if match == nil {
			return candidate{}, "format"
		}
		first, _ := strconv.Atoi(title[match[2]:match[3]])
		last, _ := strconv.Atoi(title[match[4]:match[5]])
		prefix := words(medianame.AlignTitle(title[:match[0]], q.Title))
		suffix = words(title[match[1]:])
		// S02-03 can also denote a single episode. Require a pack marker
		// when a compact dash range omits the second season prefix.
		if compactSeasonRange.MatchString(title[match[0]:match[1]]) && !packMarker.MatchString(suffix) {
			return candidate{}, "format"
		}
		ok = first == q.PackFirstSeason && last == q.PackLastSeason && (prefix == words(q.Title) || prefix == words(q.Title)+" "+q.Year)
		if packExtra.MatchString(suffix) || numericRange.MatchString(suffix) {
			return candidate{}, "format"
		}
	} else if q.SeasonPack {
		if !ok {
			suffix, ok = strings.CutPrefix(normalized, fmt.Sprintf("%s %s s%02d ", words(q.Title), q.Year, q.Season))
		}
		if !ok {
			if span, found := medianame.SeasonPackLabel(matchingTitle); found && span.Season == q.Season {
				// A partial selection still downloads the entire season. Only
				// the complete provider lineup can authorize a numbered range.
				if span.Last != 0 && span.Last != q.SeasonEpisodeCount {
					return candidate{}, "title"
				}
				prefix, want := medianame.TitleWords(span.Prefix), medianame.TitleWords(q.Title)
				ok = prefix == want || prefix == want+" "+q.Year
				suffix = words(span.Suffix)
			}
		}
		if ok && (packExtra.MatchString(suffix) || numericRange.MatchString(suffix)) {
			return candidate{}, "format"
		}
	} else if q.Episode > 0 {
		if !ok {
			suffix, ok = strings.CutPrefix(normalized, fmt.Sprintf("%s %s s%02de%02d ", words(q.Title), q.Year, q.Season, q.Episode))
		}
		if ok && (episodeExtra.MatchString(suffix) || numericRange.MatchString(suffix)) {
			return candidate{}, "format"
		}
	}
	if !ok {
		return candidate{}, "title"
	}
	if q.MovieEdition != "" && !medianame.MatchesEdition(suffix, q.MovieEdition) {
		return candidate{}, "edition"
	}
	facts := releaseLabels{suffix: suffix, size: *r.SizeBytes, group: parseReleaseGroup(title, q.Absolute > 0)}
	if q.Rule != nil && q.Rule.UsesLanguage() {
		if q.Rule.UsesOriginalLanguage() && !contract.ValidOriginalLanguage(q.OriginalLanguage) {
			return candidate{}, "settings"
		}
		facts.original = q.OriginalLanguage
		facts.languages = medianame.ReleaseLanguages(suffix, facts.group, facts.original)
	}
	quality, tier, reason := facts.checkSuffix(q.Quality, q.Rule)
	if reason != "" {
		return candidate{}, reason
	}
	if pending {
		hash = resolve(r)
		if hash == "" {
			return candidate{}, "protocol"
		}
	}
	// A refreshed seeder count doesn't change the selection. Any change of
	// endpoint, identity, info hash, release name or size invalidates it.
	id := adapter.OpaqueID(c.binding(), fmt.Sprintf("%s:%d:%s:%q:%q:%d", q.RequestID, c.bindingRevision(), hash, r.Identity, r.Title, *r.SizeBytes))
	seeders := 0
	if r.Seeders != nil {
		seeders = *r.Seeders
	}
	hit := contract.MovieCandidate{RSSLastSeen: r.RSSLastSeen, Priority: c.rank(), Protocol: r.Protocol, Quality: quality, QualityTier: tier, ID: id, Title: title, Source: c.Name, SizeBytes: *r.SizeBytes, Seeders: seeders}
	// The dispatch ID pins the exact listing. A failed torrent must also
	// stay excluded when relisted with a different GUID, size or name.
	if q.Rule != nil && q.RequestID != "preview" || len(q.SkipKeys) > 0 || len(q.SkippedPacks) > 0 {
		identity := "torrent:" + hash
		if r.Protocol == "usenet" {
			// NZB URLs can contain rotating access keys. Usenet clients also use
			// the release name when looking for duplicate submissions.
			identity = "usenet:" + words(title)
		}
		scope := q.ReleaseScope
		if scope == "" {
			scope = q.RequestID
		}
		key := adapter.OpaqueID(scope, identity)
		if q.SeasonPack {
			for _, skip := range q.SkippedPacks {
				if adapter.OpaqueID(skip.Scope, identity) == skip.Key {
					return candidate{}, "previously_skipped"
				}
			}
		}
		if slices.Contains(q.SkipKeys, key) {
			return candidate{}, "previously_skipped"
		}
		if q.Rule != nil && q.RequestID != "preview" {
			hit.ReleaseKey = key
		}
	}
	if !facts.scoreRelease(q.Rule, &hit) {
		return candidate{}, "score"
	}
	return candidate{MovieCandidate: hit, hash: hash, inspectBox: verifyBox}, ""
}

// Dispatch details live only for one search. Never serialize provider links.
type releaseTarget struct {
	verifiedBox                 *adapter.Torrent
	order                       int
	hash, url, name, torrentURL string
	size                        int64
	source                      savedConnection
	viaFile                     bool
}

// Prefer magnets, then higher priority sources. Break ties with the
// pinned listing ID so concurrent searches and seeder fluctuations cannot
// silently switch the chosen provider. Keep independent NZB jobs separate.
func uniqueTorrents(items []contract.MovieCandidate, targets map[string]releaseTarget) []contract.MovieCandidate {
	type swarm struct {
		hash string
		size int64
	}
	positions := make(map[swarm]int)
	unique := items[:0]
	for _, hit := range items {
		if hit.Protocol != "torrent" {
			unique = append(unique, hit)
			continue
		}
		target := targets[hit.ID]
		key := swarm{target.hash, hit.SizeBytes}
		index, ok := positions[key]
		if !ok {
			positions[key] = len(unique)
			unique = append(unique, hit)
			continue
		}
		old := unique[index]
		if (old.RSSLastSeen == "") != (hit.RSSLastSeen == "") {
			if hit.RSSLastSeen == "" {
				unique[index] = hit
			}
			continue
		}
		oldFile, newFile := targets[old.ID].viaFile, target.viaFile
		oldRank, newRank := targets[old.ID].source.rank(), target.source.rank()
		if oldFile && !newFile || oldFile == newFile && (newRank < oldRank || newRank == oldRank && hit.ID < old.ID) {
			unique[index] = hit
		}
	}
	return unique
}

func (s *Service) movieOptions(ctx context.Context, q contract.MovieSearch) (contract.MovieOptions, map[string]releaseTarget, uint64) {
	return s.searchReleases(ctx, q, "")
}

// Only a submission needs a provider URL. Keep the chosen target private
// and discard every other URL as soon as its page has been scored.
func (s *Service) searchReleases(ctx context.Context, q contract.MovieSearch, selected string) (contract.MovieOptions, map[string]releaseTarget, uint64) {
	aliases := s.skippedNZBNames(q)
	out := contract.MovieOptions{Items: []contract.MovieCandidate{}, Clients: []contract.MovieClient{}}
	targets := map[string]releaseTarget{}
	skipped := map[string]int{}
	if q.Rule != nil && len(q.Rule.AdditionalSources) > 0 {
		if !q.Rule.ValidSources() || q.WaitedMinutes < 0 || q.WaitedMinutes > 10080 || q.RequestID == "preview" && q.WaitedMinutes != 0 {
			return out, targets, 0
		}
		out.WaitSupported = true
	}
	connections, generation := s.selectConnections(func(savedConnection) bool { return true })
	if q.Rule != nil && q.Rule.AlternateClient != nil && !q.Rule.Compatible(s.endpointsFor(connections)) {
		return out, targets, generation
	}
	// Manual previews have no saved rule. Bind their opaque release IDs to
	// the set of destinations available when the administrator made the choice.
	hasNZBClient := slices.ContainsFunc(connections, func(c savedConnection) bool { return s.canSubmit(c) && s.registry.Supports(c.Kind, "submit_nzb") })
	var destinations []string
	if q.Rule == nil {
		for _, c := range connections {
			if s.canSubmit(c) {
				destinations = append(destinations, c.binding())
			}
		}
		slices.Sort(destinations)
	}
	scope := strings.Join(destinations, ",")
	engineOnly := q.Rule != nil && slices.ContainsFunc(connections, func(c savedConnection) bool {
		return c.Kind == adapter.Engine && c.binding() == q.Rule.ClientFor(false)
	})
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, c := range connections {
		driver, def, _ := s.registry.Get(c.Kind)
		if s.canSubmit(c) && (q.Rule == nil || c.binding() == q.Rule.ClientFor(def.Protocols[0] == "usenet")) {
			out.Clients = append(out.Clients, contract.MovieClient{Protocol: def.Protocols[0], ID: c.ID, Revision: c.Revision, Name: c.Name})
		}
		searcher, ok := driver.(adapter.Searcher)
		if !ok || (!slices.Contains(def.Protocols, "torrent") && !(hasNZBClient && slices.Contains(def.Protocols, "usenet"))) {
			continue
		}
		order := 0
		wait := 0
		ageRule := q.Rule
		if q.Rule != nil {
			order = q.Rule.SourceOrder(c.binding())
			if order < 0 {
				continue
			}
			if order > 0 {
				local := *q.Rule
				wait = local.AdditionalSources[order-1].WaitMinutes
				delay := local.AdditionalSources[order-1].DelayMinutes
				local.TorrentDelay = max(local.TorrentDelay, delay)
				local.UsenetDelay = max(local.UsenetDelay, delay)
				ageRule = &local
			}
		}
		out.Sources++
		// Retain the configured binding count for rule validation, but never
		// query a Usenet-only source or let an NZB displace a stream candidate.
		if q.StreamOnly && !slices.Contains(def.Protocols, "torrent") {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, c.readTimeout())
			defer cancel()
			category := c.categories(q.Episode > 0)
			mode := backgroundQuery
			if q.Rule == nil || q.RequestID == "preview" {
				mode = manualQuery
			} else if q.SeasonPack || q.PackFirstSeason > 0 || q.AbsoluteEnd > 0 {
				mode = packQuery
			}
			req := indexerRequest{text: c.indexerQuery(q), category: category, limit: 50}
			if q.PackFirstSeason == 0 && q.Absolute == 0 && q.AirDate == "" && q.Episode > 0 && c.EpisodeQuery == "tvsearch" {
				// A combined release is discovered by its first episode. The
				// exact span is still checked against the original title.
				req.tv = &adapter.TVQuery{Title: q.Title, Season: q.Season, Episode: q.Episode}
				if q.SeasonPack {
					req.tv.Episode = 0
				}
			}
			// Stage each source independently. A late error must invalidate
			// earlier candidates and their private submission targets together.
			result := contract.MovieOptions{}
			hits := map[string]releaseTarget{}
			rejections := map[string]int{}
			var resolutionErr error
			reads := 0
			resolve := func(item adapter.Release) string {
				reader, ok := driver.(interface {
					ResolveRSSHash(context.Context, adapter.Connection, adapter.Release) (string, error)
				})
				if !ok || resolutionErr != nil {
					return ""
				}
				if reads >= 8 {
					result.SearchLimited = true
					return ""
				}
				if resolutionErr = s.reserveQuery(c, mode); resolutionErr != nil {
					return ""
				}
				reads++
				hash, err := reader.ResolveRSSHash(ctx, c.driverConnection(), item)
				s.observeSource(ctx, c, sourceDownload, err)
				if err != nil && (ctx.Err() != nil || queryDeadline(err) != "") {
					resolutionErr = err
				}
				return hash
			}
			consider := func(items []adapter.Release, seen map[string]bool) (advanced bool) {
				result.PagesRead++
				for _, item := range items {
					identity := adapter.OpaqueID("page", item.Identity)
					if item.Identity != "" && seen[identity] {
						continue
					}
					seen[identity] = true
					advanced = true
					if q.StreamOnly && item.Protocol != "torrent" {
						continue
					}
					hit, reason := matchResolvedMovie(q, c, item, resolve)
					if reason == "" && engineOnly && item.Protocol == "torrent" && (item.TorrentURL == "" || c.PrivateTrackerOrigin != "" || q.SeasonPack) {
						reason = "protocol"
					}
					if reason == "" && hit.Protocol == "usenet" && len(aliases) > 0 && aliases[adapter.OpaqueID("nzb-alias", words(hit.Title))] {
						reason = "previously_skipped"
					}
					if reason == "" {
						var retry time.Time
						reason, retry = releaseAge(ageRule, item, time.Now())
						if !retry.IsZero() {
							at := retry.UTC().Format(time.RFC3339)
							if result.RetryAt == "" || at < result.RetryAt {
								result.RetryAt = at
							}
						}
					}
					if reason != "" {
						rejections[reason]++
						continue
					}
					var verifiedBox *adapter.Torrent
					if hit.inspectBox {
						reader, ok := driver.(adapter.TorrentSource)
						if !ok || reads >= 8 || resolutionErr != nil {
							result.SearchLimited = true
							rejections["box_set"]++
							continue
						}
						if resolutionErr = s.reserveQuery(c, mode); resolutionErr != nil {
							return false
						}
						reads++
						file, err := reader.FetchTorrent(ctx, c.driverConnection(), item.TorrentURL, hit.hash, hit.SizeBytes)
						s.observeSource(ctx, c, sourceDownload, err)
						if err != nil && (ctx.Err() != nil || queryDeadline(err) != "") {
							resolutionErr = err
							return false
						}
						if err != nil || !file.CoversBox(q, hit.Title) {
							rejections["box_set"]++
							continue
						}
						hit.VerifiedBoxSet = true
						verifiedBox = &file
					}
					// Only a release that already passes all ordinary checks can
					// start a preference window. Never retain its submission target.
					if wait > q.WaitedMinutes {
						result.PendingWaitMinutes = wait
						rejections["delayed"]++
						continue
					}
					if scope != "" {
						hit.ID = adapter.OpaqueID(scope, hit.ID)
					}
					target := releaseTarget{order: order, size: hit.SizeBytes, hash: hit.hash, name: hit.Title, source: c, viaFile: item.TorrentURL != ""}
					if hit.ID == selected {
						target.torrentURL, target.url = item.TorrentURL, item.NZBURL
						// Retain only the freshly verified selected upload for this
						// dispatch. A preview never shares payloads with a later add.
						target.verifiedBox = verifiedBox
					}
					hits[hit.ID] = target
					result.Items = append(result.Items, hit.MovieCandidate)
				}
				return advanced
			}
			search := func(req indexerRequest) error {
				maxPages := c.SearchPages
				if maxPages == 0 {
					maxPages = contract.DefaultSearchPages
				}
				// A direct feed has no remote pagination. Rank the configured
				// number of listings from one immutable response per search.
				if c.Kind == adapter.TorrentRSS {
					req.limit *= maxPages
					maxPages = 1
				}
				seen := map[string]bool{}
				for n := 0; n < maxPages; n++ {
					page, err := s.queryIndexer(ctx, c, searcher, mode, req)
					if err != nil {
						return err
					}
					advanced := consider(page.Items, seen)
					if resolutionErr != nil {
						return resolutionErr
					}
					if !page.More {
						return nil
					}
					if page.NextOffset <= req.offset || !advanced && len(page.Items) > 0 {
						break
					}
					req.offset = page.NextOffset
				}
				result.SearchLimited = true
				return nil
			}
			err := search(req)
			if err == nil && len(result.Items) == 0 && c.Kind != adapter.TorrentRSS && q.PackFirstSeason > 0 && validTarget(q) {
				req.text = q.Title
				err = search(req)
			}
			mu.Lock()
			defer mu.Unlock()
			out.PagesRead += result.PagesRead
			out.SearchLimited = out.SearchLimited || result.SearchLimited
			if err != nil {
				out.Unavailable++
				if q.Rule != nil {
					if at := queryDeadline(err); at != "" && (out.QueryRetryAt == "" || at < out.QueryRetryAt) {
						out.QueryRetryAt = at
					}
				}
				return
			}
			if w := result.PendingWaitMinutes; w > 0 && (out.PendingWaitMinutes == 0 || w < out.PendingWaitMinutes) {
				out.PendingWaitMinutes = w
			}
			if result.RetryAt != "" && (out.RetryAt == "" || result.RetryAt < out.RetryAt) {
				out.RetryAt = result.RetryAt
			}
			for reason, count := range rejections {
				skipped[reason] += count
			}
			maps.Copy(targets, hits)
			out.Items = append(out.Items, result.Items...)
		})
	}
	wg.Wait()
	if q.Rule == nil {
		out.Items = uniqueTorrents(out.Items, targets)
	}
	for reason, n := range skipped {
		out.Skipped = append(out.Skipped, contract.ReleaseRejection{Reason: reason, Count: n})
	}
	sort.Slice(out.Skipped, func(i, j int) bool {
		a, b := out.Skipped[i], out.Skipped[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Reason < b.Reason
	})
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.QualityTier != b.QualityTier {
			return a.QualityTier < b.QualityTier
		}
		if a.QualityTier == 0 && q.Rule != nil && a.Quality != b.Quality {
			return q.Rule.Rank(a.Quality) < q.Rule.Rank(b.Quality)
		}
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if q.Rule != nil && targets[a.ID].order != targets[b.ID].order {
			return targets[a.ID].order < targets[b.ID].order
		}
		if q.Rule == nil && a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		if (a.RSSLastSeen == "") != (b.RSSLastSeen == "") {
			return a.RSSLastSeen == ""
		}
		if a.Seeders != b.Seeders {
			return a.Seeders > b.Seeders
		}
		if a.SizeBytes != b.SizeBytes {
			return a.SizeBytes < b.SizeBytes
		}
		return a.ID < b.ID
	})
	if q.Rule != nil && len(q.Rule.AdditionalSources) > 0 {
		// Collapse mirrors after ranking so a duplicate cannot consume a preview slot.
		seen := map[string]bool{}
		out.Items = slices.DeleteFunc(out.Items, func(hit contract.MovieCandidate) bool {
			key := "torrent:" + targets[hit.ID].hash
			if hit.Protocol == "usenet" {
				key = "usenet:" + words(hit.Title)
			}
			if seen[key] {
				return true
			}
			seen[key] = true
			return false
		})
	}
	if q.Rule != nil && q.Rule.AlternateClient == nil && len(out.Clients) == 1 {
		for _, src := range connections {
			if q.Rule.SourceOrder(src.binding()) >= 0 {
				_, def, _ := s.registry.Get(src.Kind)
				if !slices.Contains(def.Protocols, out.Clients[0].Protocol) {
					out.Clients = nil
					break
				}
			}
		}
	}
	return out, targets, generation
}
func (s *Service) dispatch(ctx context.Context, in contract.MovieDispatch) contract.MovieResult {
	return s.dispatchFor(ctx, in, "")
}
func (s *Service) dispatchFor(ctx context.Context, in contract.MovieDispatch, viewer string) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Release or client changed. Find releases again."}
	if in.DispatchID != "" {
		if !ident.ValidV7(in.DispatchID) {
			return blocked
		}
		s.writeMu.Lock()
		prior, found := s.receiptLocked(in)
		s.writeMu.Unlock()
		if found {
			return prior
		}
	}
	if in.Search.StreamOnly != (viewer != "") || in.Search.Quality != in.Selection.Quality {
		return blocked
	}
	opts, targets, generation := s.searchReleases(ctx, in.Search, in.Selection.ReleaseID)
	if r := in.Search.Rule; r != nil && len(r.AdditionalSources) > 0 && (opts.Sources != 1+len(r.AdditionalSources) || len(opts.Clients) != r.ClientCount()) {
		return blocked
	}
	// A quota on another indexer must not delay a verified selection.
	// Never substitute an alternate listing for the pinned release.
	idx := slices.IndexFunc(opts.Items, func(hit contract.MovieCandidate) bool {
		return hit.ID == in.Selection.ReleaseID && hit.Quality == in.Selection.Quality
	})
	if idx < 0 {
		if in.Search.Rule != nil && opts.QueryRetryAt != "" && opts.Sources == 1+len(in.Search.Rule.AdditionalSources) && opts.Unavailable > 0 && len(opts.Clients) == in.Search.Rule.ClientCount() && slices.ContainsFunc(opts.Clients, func(c contract.MovieClient) bool {
			return c.ID == in.Selection.ClientID && c.Revision == in.Selection.ClientRevision
		}) {
			return contract.MovieResult{Status: "deferred", QueryRetryAt: opts.QueryRetryAt}
		}
		return blocked
	}
	release := targets[in.Selection.ReleaseID]
	hash := release.hash
	if hash == "" {
		return blocked
	}
	// Serialize the final duplicate check and add against edits and other submissions.
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if prior, found := s.receiptLocked(in); found {
		return prior
	}
	connections, current := s.selectConnections(func(c savedConnection) bool {
		return s.canSubmit(c) && c.ID == in.Selection.ClientID && c.Revision == in.Selection.ClientRevision
	})
	if current != generation || len(connections) != 1 || ctx.Err() != nil {
		return blocked
	}
	c := connections[0]
	if viewer != "" && (c.Kind != adapter.Engine || release.url != "" || in.Search.Rule == nil || in.DispatchID != "") {
		return blocked
	}
	if c.Kind == adapter.Engine && (release.source.PrivateTrackerOrigin != "" || release.torrentURL == "" || in.Search.SeasonPack) {
		return blocked
	}
	if in.Search.Rule != nil && c.binding() != in.Search.Rule.ClientFor(release.url != "") {
		return blocked
	}
	driver, _, _ := s.registry.Get(c.Kind)
	if release.url != "" || release.torrentURL != "" {
		if err := s.cooldown(release.source); err != nil {
			return contract.MovieResult{Status: "blocked", Message: err.Error()}
		}
	}
	if release.url != "" {
		client, canSubmit := driver.(adapter.NZBClient)
		origin, _, _ := s.registry.Get(release.source.Kind)
		reader, canRead := origin.(adapter.NZBSource)
		if !canRead || !canSubmit || !c.AllowSubmissions {
			return blocked
		}
		ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
		defer cancel()
		payload, err := reader.FetchNZB(ctx, release.source.driverConnection(), release.url)
		s.observeSource(ctx, release.source, sourceDownload, err)
		if err != nil {
			return contract.MovieResult{Status: "blocked", Message: "Could not retrieve the NZB from the selected source."}
		}
		return s.submitNZBOnce(in, c, opts.Items[idx].ReleaseKey, release.name, adapter.NZBIdentity(payload), func() contract.MovieResult {
			return client.SubmitNZB(ctx, c.driverConnection(), release.name, payload)
		})
	}
	target, ok := driver.(adapter.MagnetClient)
	if !ok && release.torrentURL == "" {
		return blocked
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	folder := c.MovieFolder
	if in.Search.Episode > 0 {
		folder = c.SeriesFolder
	}
	destination := ""
	if folder != "" {
		if !contract.ValidDownloadFolders(c.DownloadFolders, c.RemoteDownloadRoot) {
			return blocked
		}
		destination = path.Join(c.RemoteDownloadRoot, folder)
	}
	if release.torrentURL != "" {
		origin, _, _ := s.registry.Get(release.source.Kind)
		reader, canRead := origin.(adapter.TorrentSource)
		client, canUpload := driver.(adapter.TorrentClient)
		if !canRead || !canUpload {
			return blocked
		}
		var file adapter.Torrent
		if release.verifiedBox != nil {
			file = *release.verifiedBox
		} else {
			var err error
			file, err = reader.FetchTorrent(ctx, release.source.driverConnection(), release.torrentURL, hash, release.size)
			s.observeSource(ctx, release.source, sourceDownload, err)
			if err != nil {
				return contract.MovieResult{Status: "blocked", Message: "Could not verify the v1 torrent. Check its hash, size and tracker settings."}
			}
		}
		if viewer != "" {
			return s.startStream(ctx, c, hash, file, viewer, driver)
		}
		return s.submitTorrentOnce(in, c, hash, func() contract.MovieResult {
			conn := c.driverConnection()
			if c.Kind == "deluge" && s.protectTracker(release.source.PrivateTrackerOrigin) {
				conn.ProtectSeeding = true
			}
			return client.SubmitTorrent(ctx, conn, file, destination)
		})
	} else if folder == "" {
		return s.submitTorrentOnce(in, c, hash, func() contract.MovieResult {
			return target.SubmitMagnet(ctx, c.driverConnection(), hash)
		})
	} else {
		routed, ok := target.(adapter.FolderClient)
		if !ok {
			return blocked
		}
		return s.submitTorrentOnce(in, c, hash, func() contract.MovieResult {
			return routed.SubmitMagnetTo(ctx, c.driverConnection(), hash, destination)
		})
	}
}
func (s *Service) registerNative(mux *http.ServeMux, token string) {
	mux.Handle("GET /v1/movie/endpoints", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { respond(w, s.movieEndpoints(), nil) })))
	mux.Handle("POST /v1/movie/torrent-presence", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.TransferLookup
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		respond(w, contract.TorrentPresence{Absent: s.delugeAbsent(r.Context(), in)}, nil)
	})))
	mux.Handle("POST /v1/movie/deluge-scan", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.DelugeScan
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		data, err := s.scanDeluge(r.Context(), in)
		respond(w, data, err)
	})))
	mux.Handle("POST /v1/movie/existing-deluge", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.ExistingTransfer
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		data, err := s.existingDeluge(r.Context(), in)
		respond(w, data, err)
	})))
	mux.Handle("POST /v1/movie/completion", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in contract.TransferLookup
		if err := decode(w, r, &in); err != nil {
			respond(w, nil, err)
			return
		}
		respond(w, s.transferFile(r.Context(), in), nil)
	})))
	for _, action := range []string{"preview", "submit", "receipt", "stream"} {
		mux.Handle("POST /v1/movie/"+action, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var in contract.MovieDispatch
			if decode(w, r, &in) != nil || words(in.Search.Title) == "" || len(in.Search.Title) > 512 || !validTarget(in.Search) || in.Search.RequestID == "" || !slices.Contains([]string{"720p", "1080p", "2160p"}, in.Search.Quality) {
				respond(w, nil, fail(400, "Invalid movie search"))
				return
			}
			if action == "stream" {
				viewer := r.Header.Get("X-Cask-Subject")
				if viewer == "" || len(viewer) > 256 || in.DispatchID != "" || in.Search.Rule == nil {
					w.WriteHeader(403)
					return
				}
				respond(w, s.dispatchFor(r.Context(), in, viewer), nil)
				return
			}
			if action == "receipt" {
				if !ident.ValidV7(in.DispatchID) {
					respond(w, nil, fail(400, "Invalid dispatch ID"))
					return
				}
				s.writeMu.Lock()
				result, _ := s.receiptLocked(in)
				s.writeMu.Unlock()
				respond(w, result, nil)
				return
			}
			if action == "submit" {
				respond(w, s.dispatch(r.Context(), in), nil)
				return
			}
			opts, targets, _ := s.movieOptions(r.Context(), in.Search)
			if in.Search.Rule == nil {
				limitManualPreview(&opts, targets)
			} else if r.URL.Query().Get("top") == "4" {
				opts.EligibleCount = len(opts.Items)
				opts.Items = opts.Items[:min(len(opts.Items), 4)]
			}
			respond(w, opts, nil)
		})))
	}
}

// Bound manual responses after ranking and cross-source deduplication.
// Dispatch still checks the full set if a selected release changes rank.
func limitManualPreview(opts *contract.MovieOptions, targets map[string]releaseTarget) {
	opts.EligibleCount = len(opts.Items)
	counts := map[string]int{}
	opts.Items = slices.DeleteFunc(opts.Items, func(hit contract.MovieCandidate) bool {
		source := targets[hit.ID].source.ID
		counts[source]++
		return counts[source] > 50
	})
}

func (s *Service) delugeAbsent(ctx context.Context, in contract.TransferLookup) bool {
	c, ok := s.connection(in.ClientID)
	if !ok || c.Kind != "deluge" || !s.canSubmit(c) || c.Revision != in.ClientRevision || c.binding() != in.ClientBinding {
		return false
	}
	driver, _, _ := s.registry.Get(c.Kind)
	reader, ok := driver.(interface {
		TorrentAbsent(context.Context, adapter.Connection, string) bool
	})
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	return reader.TorrentAbsent(ctx, c.driverConnection(), in.Hash)
}

func (s *Service) transferFile(ctx context.Context, in contract.TransferLookup) contract.TransferFile {
	c, ok := s.connection(in.ClientID)
	driver, _, _ := s.registry.Get(c.Kind)
	reader, canRead := driver.(adapter.CompletedFileReader)
	// Inspecting an existing Deluge file needs only a read-only queue.
	// Its exact saved connection must still match. Dispatch remains opt-in.
	readDeluge := c.Enabled && c.Kind == "deluge" && in.ClientBinding != "" && c.binding() == in.ClientBinding
	if !ok || (!readDeluge && !s.canSubmit(c)) || c.Revision != in.ClientRevision || !canRead || in.ClientBinding != "" && c.binding() != in.ClientBinding {
		return contract.TransferFile{Status: "changed"}
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	var file contract.TransferFile
	if in.SelectedDeluge {
		selected, ok := driver.(adapter.DelugeSelectionReader)
		if !readDeluge || !ok {
			return contract.TransferFile{Status: "changed"}
		}
		file = selected.SelectedVideos(ctx, c.driverConnection(), in.Hash)
	} else if pack, ok := driver.(adapter.PackReader); ok && (in.Season > 0 && in.Episode > 0 || in.MovieEdition != "" || in.MovieTitle != "") {
		file = pack.CompletedEpisode(ctx, c.driverConnection(), in.Hash, medianame.VideoTarget{BoxTitleKey: in.BoxTitleKey, MovieEdition: in.MovieEdition, MovieTitle: in.MovieTitle, MovieYear: in.MovieYear, Season: in.Season, Episode: in.Episode, Absolute: in.Absolute})
	} else {
		file = reader.CompletedFile(ctx, c.driverConnection(), in.Hash)
	}
	return mappedTransfer(c, file)
}

func mappedTransfer(c savedConnection, file contract.TransferFile) contract.TransferFile {
	for i, v := range file.Videos {
		file.Videos[i].Name = adapter.CleanTitle(c.driverConnection(), path.Base(v.Path))
	}
	file.DownloadMapping = c.DownloadMapping
	return file
}

// The offline sample and live candidate path share all suffix gates.
func (l releaseLabels) checkSuffix(preferred string, rule *contract.MovieRule) (string, int, string) {
	suffix := l.suffix
	if unsafeRelease.MatchString(suffix) {
		return "", 0, "format"
	}
	qualities := resolutions.FindAllString(suffix, 2)
	if len(qualities) != 1 {
		return "", 0, "resolution"
	}
	quality := qualities[0]
	if rule == nil && quality != preferred || rule != nil && rule.Rank(quality) < 0 {
		return "", 0, "resolution"
	}
	tier := 0
	if rule != nil && len(rule.QualityTiers) > 0 {
		tier = sourceTier(suffix, quality, rule.QualityTiers)
		if tier == 0 {
			return "", 0, "quality_source"
		}
	}
	if rule != nil && !matchesCodec(suffix, rule.Codec) {
		return "", 0, "codec"
	}
	if reason := l.rejectLabels(rule); reason != "" {
		return "", 0, reason
	}
	// A resolution alone cannot distinguish stereoscopic video. Preserve
	// more specific rejection reasons and allow deliberate 3D profiles.
	if matchesLabels(suffix, "3D") && (rule == nil || !matchesLabels("3d", rule.EditionLabels)) {
		return "", 0, "format"
	}
	return quality, tier, ""
}
