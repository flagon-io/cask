package discovery

import (
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func (st *state) wantedTags() map[string]bool {
	names := map[string]bool{}
	for _, m := range st.Monitors {
		for _, t := range m.Tags {
			names[t] = true
		}
	}
	return names
}

// Resolve under the same state lock used to commit new monitors. A subscription
// keeps its own bindings, permissions and original rule for explicit opt-out.
func (st *state) futurePolicy(tag string, base monitorPolicy, names map[string]bool) (monitorPolicy, *contract.FutureRouteStatus) {
	if tag == "" {
		return base, nil
	}
	status := &contract.FutureRouteStatus{Tag: tag}
	if routes := st.Profiles.TagRoutes; routes != nil {
		for _, r := range *routes {
			if r.Tag == tag {
				status.Profile = r.Profile
				break
			}
		}
	}
	p, ok := profileByName(st.Profiles.Items, status.Profile)
	if !ok {
		status.Problem = "Missing tag route. Restore the mapping or change the subscription route."
		return base, status
	}
	status.Quality = p.Quality
	base.Rule.QualityLimits = p.QualityLimits
	if base.Rule.RequiredAudioLanguages != "" && !base.Rule.CopyToLibrary {
		status.Problem = "The routed profile requires library imports for audio language checks."
		return base, status
	}
	if !base.valid() {
		status.Problem = "The routed profile cannot meet this subscription’s upgrade settings."
		return base, status
	}
	if names == nil {
		names = st.wantedTags()
	}
	if !names[tag] && len(names) >= 128 {
		status.Problem = "Wanted has 128 tags. Free a tag before adding new titles."
	}
	return base, status
}

func (st *state) reviewedRoute(choice *contract.FutureRoute, base monitorPolicy) (string, error) {
	if choice == nil {
		return "", nil
	}
	if !tagName.MatchString(choice.Tag) || choice.Revision < 1 {
		return "", failure(400, "Choose a mapped tag and its current profile revision")
	}
	if choice.Revision != st.Profiles.Revision {
		return "", failure(412, "Tag routes or quality profiles changed. Review the current settings.")
	}
	_, status := st.futurePolicy(choice.Tag, base, nil)
	if status.Problem != "" {
		return "", failure(409, status.Problem)
	}
	return choice.Tag, nil
}

func (s *Service) changeFutureRouteLocked(id string, in contract.MonitorWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	next := s.state
	if i := slices.IndexFunc(next.MovieFollowing, func(f movieFollow) bool { return f.ID == id }); i >= 0 {
		f := next.MovieFollowing[i]
		if f.Revision != in.Revision {
			return none, failure(412, "Subscription changed. Review it again.")
		}
		tag, err := next.reviewedRoute(in.FutureRoute, moviePolicy(f.Selection))
		if err != nil || tag == f.RouteTag {
			return none, err
		}
		f.RouteTag = tag
		f.Revision++
		next.MovieFollowing = slices.Clone(next.MovieFollowing)
		next.MovieFollowing[i] = f
	} else {
		i := slices.IndexFunc(next.Following, func(f seasonFollow) bool { return f.ID == id })
		if i < 0 {
			return none, failure(404, "Subscription not found")
		}
		f := next.Following[i]
		if f.Revision != in.Revision {
			return none, failure(412, "Subscription changed. Review it again.")
		}
		tag, err := next.reviewedRoute(in.FutureRoute, f.monitorPolicy)
		if err != nil || tag == f.RouteTag {
			return none, err
		}
		f.RouteTag = tag
		f.Revision++
		f.Next = time.Now().UTC()
		next.Following = slices.Clone(next.Following)
		next.Following[i] = f
	}
	return contract.MonitorResult{Count: 1}, s.commit(next)
}

func (st *state) appendFollowEpisodes(f seasonFollow, targets []monitorRecord, total int) string {
	for i := range targets {
		targets[i].RequestID = f.RequestID
	}
	policy, status := st.futurePolicy(f.RouteTag, f.monitorPolicy, nil)
	if status != nil {
		if status.Problem != "" {
			return status.Problem
		}
		for i := range targets {
			targets[i].Tags = []string{status.Tag}
			targets[i].TagRevision = 1
		}
	}
	if f.StartAt != nil && targets[0].Media.SeasonNumber == f.StartAt.Season && f.StartAt.Episode > 1 {
		// Even a sparse provider listing must not enable a whole pack here.
		policy.PreferPacks = false
	}
	if _, err := appendSubscription(st, targets, policy, total); err != nil {
		return "Could not add episodes. Check the monitor limit."
	}
	return ""
}
