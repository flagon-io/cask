package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
)

var errPackUnaired = failure(409, "Every episode in every included season must have aired.")

func validExtraSeasons(in contract.MonitorInput) bool {
	if in.MatchBoxTitles && !in.InspectBoxSets {
		return false
	}
	if len(in.AdditionalSeasons) == 0 {
		return !in.ListedPack && !in.InspectBoxSets
	}
	if !in.SeasonPack || !in.Rule.CopyToLibrary || in.AbsoluteStart != 0 || in.Season < 1 || len(in.AdditionalSeasons) > 9 {
		return false
	}
	count := len(in.Episodes)
	previous := in.Season
	for _, p := range in.AdditionalSeasons {
		if p.Season <= previous || p.Season > 999 || !in.ListedPack && p.Season-in.Season >= 10 || len(p.Episodes) == 0 {
			return false
		}
		previous = p.Season
		count += len(p.Episodes)
	}
	return count <= 250
}

func packBounds(m contract.Media) (int, int) {
	if p := m.PackSpan; p != nil {
		return p.First, p.Last
	}
	return m.SeasonNumber, m.SeasonNumber
}

func listedSeasons(m contract.Media) []int {
	if m.PackSpan == nil {
		return nil
	}
	return m.PackSpan.Listed
}

func samePackScope(a, b contract.Media) bool {
	first, last := packBounds(a)
	start, end := packBounds(b)
	return first == start && last == end && slices.Equal(listedSeasons(a), listedSeasons(b))
}

func packContainsSeason(m contract.Media, season int) bool {
	first, last := packBounds(m)
	return first <= season && season <= last && (len(listedSeasons(m)) == 0 || slices.Contains(listedSeasons(m), season))
}

func overlapsSeasons(a, b contract.Media) bool {
	first, last := packBounds(a)
	start, end := packBounds(b)
	if list := listedSeasons(a); len(list) > 0 {
		return slices.ContainsFunc(list, func(n int) bool { return packContainsSeason(b, n) })
	}
	if len(listedSeasons(b)) > 0 {
		return overlapsSeasons(b, a)
	}
	return first <= end && start <= last
}

func validPackSpan(m contract.Media) bool {
	p := m.PackSpan
	if p == nil {
		return true
	}
	if list := p.Listed; len(list) > 0 {
		if !medianame.ValidSeasonList(list) || list[0] != p.First || list[len(list)-1] != p.Last {
			return false
		}
	} else if p.Last-p.First >= 10 {
		return false
	}
	if p.MatchTitles && len(p.BoxEpisodeCounts) < 2 || p.TitleKey != "" && (!p.MatchTitles || !validBinding.MatchString(p.TitleKey)) {
		return false
	}
	if len(p.BoxEpisodeCounts) > 0 {
		expected := p.Last - p.First + 1
		if len(p.Listed) > 0 {
			expected = len(p.Listed)
		}
		if len(p.BoxEpisodeCounts) != expected || slices.ContainsFunc(p.BoxEpisodeCounts, func(n int) bool { return n < 1 || n > 9999 }) {
			return false
		}
	}
	return m.Kind == "series" && m.EpisodeEnd == 0 && m.AbsoluteStart == 0 && !m.Daily && m.AirTime == nil && m.TVMazeID == 0 && p.First > 0 && p.Last > p.First && p.Last <= 999 && packContainsSeason(m, m.SeasonNumber) && validBinding.MatchString(p.Snapshot)
}

type packCoordinates struct{ season, episode int }
type seasonBundle struct {
	counts    []int
	rows      map[packCoordinates]contract.Episode
	episodes  []contract.Episode
	snapshot  string
	titleKeys map[packCoordinates]string
}

// Check unselected episodes too. Bind the review to the provider identities
// in canonical order so a renumbering cannot silently change the file set.
func (s *Service) bundle(ctx context.Context, m contract.Media, current contract.Season, now time.Time) (seasonBundle, error) {
	out := seasonBundle{rows: map[packCoordinates]contract.Episode{}}
	first, last := packBounds(m)
	seen := map[int]bool{}
	digest := sha256.New()
	for n := first; n <= last; n++ {
		if !packContainsSeason(m, n) {
			continue
		}
		season := current
		if season.Number != n {
			var err error
			season, err = s.season(ctx, m.TMDBID, n)
			if err != nil {
				return seasonBundle{}, err
			}
		}
		if len(season.Episodes) == 0 {
			return seasonBundle{}, failure(409, "Every season in the pack needs confirmed episodes.")
		}
		out.counts = append(out.counts, len(season.Episodes))
		episodes := slices.Clone(season.Episodes)
		slices.SortFunc(episodes, func(a, b contract.Episode) int { return a.Number - b.Number })
		if m.PackSpan.MatchTitles && len(out.episodes)+len(episodes) > 500 {
			return seasonBundle{}, failure(409, "Episode title matching supports up to 500 episodes across all included seasons.")
		}
		for i, ep := range episodes {
			if ep.Number != i+1 || ep.ProviderID < 1 || seen[ep.ProviderID] {
				return seasonBundle{}, failure(409, "Cannot verify every episode identity in this pack.")
			}
			if ep.AirDate == "" || ep.AirDate > now.UTC().Format(time.DateOnly) {
				return seasonBundle{}, errPackUnaired
			}
			seen[ep.ProviderID] = true
			fmt.Fprintf(digest, "%d/%d/%d;", n, ep.Number, ep.ProviderID)
			if m.PackSpan.MatchTitles {
				fmt.Fprintf(digest, "title=%q;", medianame.Words(ep.Name))
			}
			out.rows[packCoordinates{n, ep.Number}] = ep
			out.episodes = append(out.episodes, ep)
		}
	}
	if m.PackSpan.MatchTitles {
		out.titleKeys = make(map[packCoordinates]string)
		seenTitles := map[string]packCoordinates{}
		for coord, ep := range out.rows {
			key := medianame.BoxTitleKey(coord.season, ep.Name)
			if key == "" {
				continue
			}
			if prior, dup := seenTitles[key]; dup {
				delete(out.titleKeys, prior)
				continue
			}
			seenTitles[key] = coord
			out.titleKeys[coord] = key
		}
		if m.PackSpan.Snapshot != "" && out.titleKeys[packCoordinates{m.SeasonNumber, m.EpisodeNumber}] != m.PackSpan.TitleKey {
			return seasonBundle{}, failure(409, "The episode title changed. Review the pack before downloading.")
		}
	}
	out.snapshot = fmt.Sprintf("%x", digest.Sum(nil))
	if m.PackSpan.Snapshot != "" && m.PackSpan.Snapshot != out.snapshot || len(m.PackSpan.BoxEpisodeCounts) > 0 && !slices.Equal(m.PackSpan.BoxEpisodeCounts, out.counts) {
		return seasonBundle{}, failure(409, "The multi-season episode list changed. Review the pack before downloading.")
	}
	return out, nil
}

func (s *Service) multiTargets(ctx context.Context, in contract.MonitorInput, media contract.Media, current contract.Season) ([]monitorRecord, error) {
	media.PackSpan = &contract.PackSpan{MatchTitles: in.MatchBoxTitles, First: in.Season, Last: in.AdditionalSeasons[len(in.AdditionalSeasons)-1].Season}
	if in.ListedPack {
		media.PackSpan.Listed = []int{in.Season}
		for _, pick := range in.AdditionalSeasons {
			media.PackSpan.Listed = append(media.PackSpan.Listed, pick.Season)
		}
	}
	data, err := s.bundle(ctx, media, current, time.Now())
	if err != nil {
		return nil, err
	}
	media.PackSpan.Snapshot = data.snapshot
	if in.InspectBoxSets {
		media.PackSpan.BoxEpisodeCounts = data.counts
	}
	var records []monitorRecord
	for _, pick := range append([]contract.PackSeason{{Season: in.Season, Episodes: in.Episodes}}, in.AdditionalSeasons...) {
		for _, n := range pick.Episodes {
			key := packCoordinates{pick.Season, n}
			ep, ok := data.rows[key]
			if !ok {
				return nil, failure(409, "Choose distinct episodes from each season. Refresh if the selection changed.")
			}
			delete(data.rows, key)
			m := media
			m.SeasonNumber, m.EpisodeNumber, m.ReleaseDate = pick.Season, n, ep.AirDate
			data.bindTitle(&m)
			records = append(records, monitorRecord{Media: m, EpisodeName: ep.Name})
		}
	}
	return records, nil
}

// Each monitor has its own coordinate. Never overwrite a sibling's key
// when adding an episode to an already imported pack.
func (b seasonBundle) bindTitle(m *contract.Media) {
	if m.PackSpan != nil && m.PackSpan.MatchTitles {
		p := *m.PackSpan
		p.TitleKey = b.titleKeys[packCoordinates{m.SeasonNumber, m.EpisodeNumber}]
		m.PackSpan = &p
	}
}

func (s *Service) verifyPackSchedule(ctx context.Context, r contract.Request, j fulfillmentJob, season *contract.Season, now time.Time) (bool, error) {
	if r.Media.PackSpan == nil {
		return s.checkPackSchedule(r, j, *season, now)
	}
	data, err := s.bundle(ctx, r.Media, *season, now)
	if err != nil {
		if err == errPackUnaired {
			return s.holdEpisode(r, j, r.Media, now, "monitoring", "Waiting for every included season to air. Checking again in six hours.", 6*time.Hour)
		}
		if e, ok := err.(serviceError); ok && e.status == 409 {
			return s.holdEpisode(r, j, r.Media, now, "blocked", e.Error(), 0)
		}
		return s.holdEpisode(r, j, r.Media, now, "monitoring", "Cannot verify all seasons. Retrying in one hour.", time.Hour)
	}
	// The size rule applies to the full transfer.
	season.Episodes = data.episodes
	return false, nil
}

// Create the group atomically. An identical repeat is a no-op, but never
// attach new monitors to an already submitted pack via this operation.
func (s *Service) addMultiLocked(in contract.MonitorInput, targets []monitorRecord) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	media := targets[0].Media
	existing := ""
	count := 0
	for _, old := range s.state.Monitors {
		if !sameTitle(media, old.Media) || !overlapsSeasons(media, old.Media) {
			continue
		}
		j := s.state.Jobs[old.ID]
		selected := slices.ContainsFunc(targets, func(row monitorRecord) bool {
			return row.Media.SeasonNumber == old.Media.SeasonNumber && covers(old.Media, row.Media.EpisodeNumber)
		})
		if j.PackGroup == "" && j.PackTrial == "" && !selected {
			continue
		}
		if j.PackGroup == "" || !sameBatch(media, old.Media) || existing != "" && existing != j.PackGroup || !sameRule(j.Rule, &in.Rule) || old.Media.SearchTitle != media.SearchTitle || old.Media.UseLinkedSeries != media.UseLinkedSeries || old.Media.FilenameTemplate != media.FilenameTemplate || j.AutoReplace != in.AutoReplace || j.Upgrade != in.Upgrade || j.UpgradeScore != in.UpgradeScore || j.AutoExtension != in.AutoExtension {
			return none, failure(409, "A pack or selected episode is already monitored. Review Wanted first.")
		}
		existing = j.PackGroup
		if selected {
			count++
		}
	}
	if count == len(targets) {
		return none, nil
	}
	if existing != "" {
		return none, failure(409, "Use Add from pack on the existing transfer.")
	}
	next := s.state
	out, err := appendTargets(&next, targets, policyFor(in), true)
	if err != nil {
		return none, err
	}
	if out.Count != len(targets) {
		return none, failure(409, "Episode selection changed. Review Wanted first.")
	}
	group, err := ident.NewV7()
	if err != nil {
		return none, failure(503, "Could not create pack")
	}
	for id, j := range next.Jobs {
		if _, old := s.state.Jobs[id]; !old {
			j.PackGroup = group
			next.Jobs[id] = j
		}
	}
	return out, s.commit(next)
}
