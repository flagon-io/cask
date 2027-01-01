package discovery

import (
	"context"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

const maxFollows = 250

// Store the exact policy selected at subscription time. Missing fields on
// older subscriptions preserve the original no-upgrade, no-retry behavior.
type monitorPolicy struct {
	AutoExtension bool                  `json:"auto_extension,omitempty"`
	PreferPacks   bool                  `json:"prefer_packs,omitempty"`
	Rule          acquisition.MovieRule `json:"rule"`
	Upgrade       bool                  `json:"upgrade,omitempty"`
	UpgradeScore  int                   `json:"upgrade_score,omitempty"`
	AutoReplace   bool                  `json:"auto_replace,omitempty"`
}

func policyFor(in contract.MonitorInput) monitorPolicy {
	return monitorPolicy{AutoExtension: in.AutoExtension, PreferPacks: in.PreferPacks, Rule: in.Rule, Upgrade: in.Upgrade, UpgradeScore: in.UpgradeScore, AutoReplace: in.AutoReplace}
}

func (p monitorPolicy) valid() bool {
	if p.PreferPacks && !p.Rule.CopyToLibrary {
		return false
	}
	if !validRule(&p.Rule) || p.AutoReplace && !p.Rule.CopyToLibrary {
		return false
	}
	if p.Upgrade {
		return validUpgrade(&p.Rule, p.UpgradeScore)
	}
	return !p.AutoExtension && p.UpgradeScore == 0
}

// Remember the announced numbers separately from active jobs. Removing a
// monitor is deliberate and a later metadata refresh must not recreate it.
type seasonFollow struct {
	Sonarr            *catalog.SonarrSubscription `json:"sonarr,omitempty"`
	RequestID         string                      `json:"request_id,omitempty"`
	StagedFrom        *catalog.WantedIdentity     `json:"staged_from,omitempty"`
	AbsolutePositions []int                       `json:"absolute_positions,omitempty"`
	RouteTag          string                      `json:"route_tag,omitempty"`
	Paused            bool                        `json:"paused,omitempty"`
	FromSeason        int                         `json:"from_season,omitempty"`
	StartAt           *contract.SeriesStart       `json:"start_at,omitempty"`
	// Progress protects background writes without invalidating a viewer's stop action.
	Progress uint64         `json:"progress,omitempty"`
	All      bool           `json:"all,omitempty"`
	Pending  []int          `json:"pending,omitempty"`
	Seen     map[int][]int  `json:"seen,omitempty"`
	ID       string         `json:"id"`
	Revision int            `json:"revision"`
	Series   contract.Media `json:"series"`
	monitorPolicy
	Known   []int     `json:"known"`
	Next    time.Time `json:"next"`
	Problem string    `json:"problem,omitempty"`
}

func validFollows(st state) bool {
	if len(st.Following) > maxFollows || len(st.Following) > 0 && getRoute(st, "series").Enabled {
		return false
	}
	ids := map[string]bool{}
	seasons := map[[2]int]bool{}
	for _, f := range st.Following {
		m := f.Series
		if f.RequestID != "" && !slices.ContainsFunc(st.Requests, func(r contract.Request) bool {
			return r.ID == f.RequestID && r.Status == "approved" && sameTitle(r.Media, m) && (r.Season == nil && f.All || r.Season != nil && !f.All && *r.Season == m.SeasonNumber)
		}) {
			return false
		}
		k := [2]int{m.TMDBID, m.SeasonNumber}
		if !validBroadcast(m) || m.TVMazeID > 0 && f.PreferPacks || m.AbsolutePosition != 0 || !validFollowPositions(f) {
			return false
		}
		if m.AbsoluteEpisodeID != 0 || m.AbsoluteGroup != "" && (!orderKey.MatchString(m.AbsoluteGroup) || m.AbsoluteStart == 0) {
			return false
		}
		if m.UseLinkedSeries && (!movieYear.MatchString(m.Year) || strings.Contains(m.FilenameTemplate, "{id}")) {
			return false
		}
		if f.RouteTag != "" && !tagName.MatchString(f.RouteTag) || !processing.ValidTemplate(m.FilenameTemplate, true) || m.AbsoluteStart != 0 && (m.AbsoluteStart < 1 || m.AbsoluteStart > 9999 || f.All || m.Daily || f.PreferPacks) || m.Daily && f.PreferPacks || !validSearchTitle(m.Kind, m.SearchTitle) || !validAirTime(m.Kind, m.AirTime) || m.AirTime != nil && f.PreferPacks || !ident.ValidV7(f.ID) || ids[f.ID] || seasons[k] || f.Revision < 1 || f.Next.IsZero() || !f.monitorPolicy.valid() || m.Kind != "series" || m.TMDBID < 1 || m.TMDBID > 2147483647 || !f.validScope() || m.EpisodeNumber != 0 || !((f.All || f.RequestID != "") && m.Year == "") && !movieYear.MatchString(m.Year) || m.Title == "" {
			return false
		}
		ids[f.ID], seasons[k] = true, true
		seen := map[int]bool{}
		for _, n := range f.Known {
			if n < 1 || n > 9999 || seen[n] {
				return false
			}
			seen[n] = true
		}
	}
	return true
}

func seasonCheck(now time.Time) time.Time {
	return now.UTC().Add(6*time.Hour + time.Duration(rand.IntN(300))*time.Second)
}

func followSeason(st *state, m contract.Media, in contract.MonitorInput) error {
	tag, err := st.reviewedRoute(in.FutureRoute, policyFor(in))
	if err != nil {
		return err
	}
	for _, f := range st.Following {
		if sameTitle(f.Series, m) && f.All != in.FollowSeries {
			return failure(409, "Stop the existing subscription in Wanted before changing its scope. Active monitors will stay in place.")
		}
		if sameTitle(f.Series, m) && f.Series.SeasonNumber == m.SeasonNumber {
			if f.Sonarr != nil || f.Series.TVMazeID != m.TVMazeID || !slices.Equal(f.AbsolutePositions, in.AbsolutePositions) || f.RouteTag != tag || !reflect.DeepEqual(f.StartAt, in.StartAt) || max(1, f.FromSeason) != max(1, in.FromSeason) || f.Series.UseLinkedSeries != m.UseLinkedSeries || f.Series.FilenameTemplate != m.FilenameTemplate || f.Series.AbsoluteGroup != m.AbsoluteGroup || f.Series.AbsoluteStart != m.AbsoluteStart || f.Series.Daily != m.Daily || f.Series.SearchTitle != m.SearchTitle || !reflect.DeepEqual(f.Series.AirTime, m.AirTime) || !reflect.DeepEqual(f.monitorPolicy, policyFor(in)) {
				return failure(409, "Already following with different settings. Stop following in Wanted before changing the rule.")
			}
			return nil
		}
	}
	if len(st.Following) >= maxFollows {
		return failure(409, "Already following 250 seasons or series")
	}
	id, err := ident.NewV7()
	if err != nil {
		return failure(503, "Could not create season subscription")
	}
	m.EpisodeNumber = 0
	m.BroadcastAt, m.TVMazeEpisodeID = "", 0
	m.AbsoluteEpisodeID = 0
	m.AbsolutePosition = 0
	m.DailyPart = 0
	m.DailyTitle, m.DailyEpisodeID = "", 0
	m.ReleaseDate = ""
	f := seasonFollow{AbsolutePositions: slices.Clone(in.AbsolutePositions), RouteTag: tag, ID: id, Revision: 1, Series: m, monitorPolicy: policyFor(in), Known: slices.Clone(in.Episodes), Next: seasonCheck(time.Now())}
	if in.FollowSeries {
		f.All = true
		if in.FromSeason > 1 {
			f.FromSeason = in.FromSeason
		}
		if in.StartAt != nil {
			start := *in.StartAt
			f.StartAt = &start
		}
		if m.Year != "" {
			f.Pending = f.regularSeasons(m.SeasonNumbers)
		} else {
			f.Problem = "Waiting for a confirmed premiere year."
		}
		f.Series.SeasonNumbers = nil
		if len(f.Pending) > 0 {
			f.Next = time.Now().UTC()
		}
	}
	st.Following = append(slices.Clone(st.Following), f)
	return nil
}
func (s *Service) changeFollowLocked(id string, revision int, action string, now time.Time) (contract.MonitorResult, error) {
	i := slices.IndexFunc(s.state.Following, func(f seasonFollow) bool { return f.ID == id })
	if i < 0 {
		return contract.MonitorResult{}, failure(404, "Subscription not found")
	}
	if s.state.Following[i].Revision != revision {
		return contract.MonitorResult{}, failure(412, "Subscription changed. Refresh before continuing.")
	}
	next := s.state
	next.Following = slices.Clone(next.Following)
	f := &next.Following[i]
	switch action {
	case "unfollow":
		next.Following = slices.Delete(next.Following, i, i+1)
	case "pause_follow", "resume_follow":
		pause := action == "pause_follow"
		if f.Paused == pause {
			return contract.MonitorResult{}, nil
		}
		f.Paused = pause
		if !pause {
			f.Next = now.UTC()
		}
		f.Revision++
	case "check_follow":
		if f.Paused {
			return contract.MonitorResult{}, failure(409, "Resume the subscription before checking for new episodes.")
		}
		if !f.Next.After(now) {
			return contract.MonitorResult{}, nil
		}
		f.Next = now.UTC()
		f.Revision++
	default:
		return contract.MonitorResult{}, failure(400, "Unknown subscription action")
	}
	return contract.MonitorResult{Count: 1}, s.commit(next)
}

// Poll at most one due season per tick. Fetch metadata outside the lock and
// discard the response if the owner stopped following during the request.
func (s *Service) refreshNextSeason(ctx context.Context, now time.Time, hint seasonViewer) (bool, error) {
	s.mu.Lock()
	var f seasonFollow
	for _, v := range s.state.Following {
		if !v.Paused && !v.Next.After(now) && (f.ID == "" || v.Next.Before(f.Next)) {
			f = v
		}
	}
	s.mu.Unlock()
	if f.ID == "" {
		if hint.request == "" {
			return false, s.refreshDistantEpisodes(ctx, now)
		}
		return false, nil
	}
	// Refresh the oldest due subscription, even if another viewer woke
	// us. Recheck request scope and permissions before ranking its jobs.
	if err := s.refreshFollow(ctx, now, f); err != nil {
		return true, err
	}
	if hint.request == "" {
		select {
		case hint = <-s.seasonWake:
		default:
		}
	}
	if hint.request == f.RequestID && hint.until.After(time.Now()) {
		_, _ = s.followRequest(hint.viewer, hint.request, &hint.episode, true)
	}
	return true, nil
}

func (s *Service) refreshFollow(ctx context.Context, now time.Time, f seasonFollow) error {
	if f.All {
		return s.refreshSeries(ctx, now, f)
	}
	var season contract.Season
	var err error
	if f.RequestID != "" && len(f.Known) == 0 {
		var media contract.Media
		media, err = s.provider.detail(ctx, s.token(), "series", f.Series.TMDBID)
		if err == nil {
			n := f.Series.SeasonNumber
			if !movieYear.MatchString(media.Year) || f.Series.TVDBID > 0 && media.TVDBID != f.Series.TVDBID || n == 0 && !media.HasSpecials || n > 0 && !slices.Contains(media.SeasonNumbers, n) {
				err = failure(409, "Season or series identity changed")
			} else {
				f.Series.Year = media.Year
				f.Series.TVDBID = media.TVDBID
			}
		}
	}
	if err == nil {
		season, err = s.season(ctx, f.Series.TMDBID, f.Series.SeasonNumber)
	}
	var broadcasts mazeShow
	if err == nil && f.Series.TVMazeID > 0 {
		broadcasts, err = s.mazeSchedule(ctx, f.Series)
	}
	var orderErr error
	var positions []int
	if err == nil {
		positions, orderErr = s.verifySeasonOrder(ctx, f.Series, season, f.AbsolutePositions, true)
		if len(f.AbsolutePositions) > 0 && len(f.Known) > 0 && firstSeasonEpisode(season) != slices.Min(f.Known) {
			orderErr = orderConflict()
			positions = nil
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.state.Following, func(v seasonFollow) bool { return f.ID == v.ID && v.Revision == f.Revision && v.Progress == f.Progress })
	if i < 0 {
		return nil
	}
	next := s.state
	next.Following = slices.Clone(next.Following)
	f.Next = seasonCheck(now)
	f.Progress++
	f.Problem = ""
	var targets []monitorRecord
	first := firstSeasonEpisode(season)
	for _, ep := range season.Episodes {
		if slices.Contains(f.Known, ep.Number) {
			continue
		}
		m := f.Series
		m.EpisodeNumber, m.ReleaseDate = ep.Number, ep.AirDate
		if m.AbsoluteGroup != "" {
			m.AbsoluteEpisodeID = ep.ProviderID
			if len(positions) > 0 {
				m.AbsolutePosition = positions[ep.Number-first]
			}
		}
		broadcasts.assign(&m, ep.Name, season)
		setDailyPart(season, &m)
		targets = append(targets, monitorRecord{Media: m, EpisodeName: ep.Name})
	}
	switch {
	case err != nil || len(season.Episodes) == 0:
		f.Problem = "Could not refresh episode metadata. Retrying in an hour."
		f.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(90))*time.Second)
	case orderErr != nil:
		f.Problem = "Cannot verify the reviewed TMDB absolute order. Check the season numbering."
		f.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(90))*time.Second)
	case slices.ContainsFunc(targets, func(t monitorRecord) bool { return !validAbsolute(t.Media) }):
		f.Problem = "Absolute episode numbers exceed 9999. Review the season numbering."
	case len(targets) > 250 || len(f.Known)+len(targets) > 2000:
		f.Problem = "Too many new episodes. Review the season manually."
	case len(targets) > 0:
		candidate := next
		if problem := candidate.appendFollowEpisodes(f, targets, len(season.Episodes)); problem != "" {
			f.Problem = problem
			f.Next = seasonCheck(now).Add(-5 * time.Hour)
		} else {
			next = candidate
			f.AbsolutePositions = positions
			f.Known = slices.Clone(f.Known)
			for _, m := range targets {
				f.Known = append(f.Known, m.Media.EpisodeNumber)
			}
		}
	}
	if err == nil && len(season.Episodes) > 0 {
		next.applyEpisodeCalendar(f.Series.TMDBID, season, now, nil)
	}
	next.Following[i] = f
	return s.commit(next)
}

func validFollowPositions(f seasonFollow) bool {
	if len(f.AbsolutePositions) == 0 {
		return true
	}
	if f.Series.AbsoluteGroup == "" || len(f.AbsolutePositions) != len(f.Known) || len(f.AbsolutePositions) > 2000 || f.Series.AbsoluteStart != f.AbsolutePositions[0] || consecutive(f.AbsolutePositions) {
		return false
	}
	seen := map[int]bool{}
	first := slices.Min(f.Known)
	for i, n := range f.AbsolutePositions {
		if n < 1 || n > 9999 || seen[n] || f.Known[i]-first >= len(f.AbsolutePositions) {
			return false
		}
		seen[n] = true
	}
	return true
}
