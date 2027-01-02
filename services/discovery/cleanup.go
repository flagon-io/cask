package discovery

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

type pendingCleanup struct {
	ID       string             `json:"id"`
	Revision int                `json:"revision"`
	File     processing.Receipt `json:"file"`
}
type cleanupState struct {
	Policy      contract.RetentionPolicy `json:"policy"`
	Pending     []pendingCleanup         `json:"pending,omitempty"`
	Due         time.Time                `json:"due,omitzero"`
	Last        time.Time                `json:"last,omitzero"`
	Message     string                   `json:"message,omitempty"`
	Interrupted string                   `json:"interrupted,omitempty"`
}

// Requests predate the UUIDv7 monitor format. Both can own a publication.
var cleanupRequestID = regexp.MustCompile(`^[0-9a-f]{32}$`)

var keepKey = regexp.MustCompile(`^(movie|series)-[1-9][0-9]{0,9}$`)

func validCleanup(p contract.RetentionPolicy) bool {
	if p.WatchDays < 0 || p.WatchDays > 3650 || p.Revision < 0 || p.Threshold < 1 || p.Threshold > 100 || p.Limit < 1 || p.Limit > 50 || p.Days < 1 || p.Days > 3650 || !slices.Contains([]string{"movie", "series", "both"}, p.Kind) || len(p.Requesters) > 500 || len(p.Keep) > 2000 {
		return false
	}
	seen := map[string]bool{}
	for _, k := range p.Keep {
		if !keepKey.MatchString(k) || seen[k] {
			return false
		}
		seen[k] = true
	}
	seen = map[string]bool{}
	for _, r := range p.Requesters {
		if strings.TrimSpace(r.Account) != r.Account || r.Account == "" || len(r.Account) > 256 || seen[r.Account] || r.Days < 1 || r.Days > 3650 {
			return false
		}
		seen[r.Account] = true
	}
	return true
}
func (c cleanupState) valid() bool {
	if c.Policy.Revision == 0 {
		return !c.Policy.Enabled && len(c.Pending) == 0
	}
	if !validCleanup(c.Policy) || len(c.Pending) > c.Policy.Limit || len(c.Pending) > 0 && (c.Due.IsZero() || !c.Policy.Enabled) {
		return false
	}
	for _, p := range c.Pending {
		if (!ident.ValidV7(p.ID) && !cleanupRequestID.MatchString(p.ID)) || p.File.Sample == "" || p.Revision < 1 {
			return false
		}
	}
	return true
}
func (c cleanupState) policy() contract.RetentionPolicy {
	p := c.Policy
	if p.Revision == 0 {
		p = contract.RetentionPolicy{Threshold: 80, Days: 30, Limit: 3, Kind: "movie"}
	}
	if p.Keep == nil {
		p.Keep = []string{}
	}
	if p.Requesters == nil {
		p.Requesters = []contract.RequesterRetention{}
	}
	return p
}

type cleanupCandidate struct {
	contract.RetentionItem
	pendingCleanup `json:"-"`
	media          contract.Media
	changed        time.Time
}

func titleKey(m contract.Media) string { return fmt.Sprintf("%s-%d", m.Kind, m.TMDBID) }

// Resolve ownership only through the original request or linked monitor.
// A second requester for the same title can protect overlapping editions.
func (st state) candidates(p contract.RetentionPolicy, now time.Time, device uint64, only string) []cleanupCandidate {
	requests := map[string]contract.Request{}
	monitors := map[string]monitorRecord{}
	rules := map[string]contract.RequesterRetention{}
	kept := map[string]bool{}
	for _, r := range p.Requesters {
		rules[r.Account] = r
	}
	for _, k := range p.Keep {
		kept[k] = true
	}
	for _, r := range st.Requests {
		requests[r.ID] = r
		if rules[r.RequestedBy].Keep {
			kept[titleKey(r.Media)] = true
		}
	}
	for _, m := range st.Monitors {
		monitors[m.ID] = m
	}
	var out []cleanupCandidate
	for id, j := range st.Jobs {
		if only != "" && id != only || j.Published == nil || j.Display.Status != "imported" {
			continue
		}
		r := requests[id]
		media := r.Media
		if m, ok := monitors[id]; ok {
			media = m.Media
			r = requests[m.RequestID]
		}
		if media.TMDBID < 1 {
			continue
		}
		f := j.Published.Library
		key := titleKey(media)
		row := contract.RetentionItem{ID: id, Key: key, Title: media.Title, Requester: r.RequestedBy, Bytes: f.Size}
		if media.EpisodeNumber > 0 {
			row.Title += fmt.Sprintf(" S%02dE%02d", media.SeasonNumber, media.EpisodeNumber)
		}
		changed, err := time.Parse(time.RFC3339Nano, j.Display.UpdatedAt)
		days := p.Days
		if rule, ok := rules[r.RequestedBy]; ok {
			days = rule.Days
		}
		switch {
		case rules[r.RequestedBy].Keep:
			row.Reason = "Protected requester"
		case kept[key]:
			row.Reason = "Protected title"
		case p.Kind != "both" && p.Kind != media.Kind:
			row.Reason = "Outside file type"
		case r.Status != "approved" || r.RequestedBy == "" || titleKey(r.Media) != key:
			row.Reason = "No verified requester"
		case !j.Display.Native || j.Selection == nil || j.Published.Download.Sample == "" || j.Published.SelectedDeluge || j.Adopted || j.LinkedMovie || j.LinkedSeriesID != "" || j.Published.RecoveryOnly || j.Published.RecoveredLink || j.Upgrade || j.Installed != nil || j.MovieSet != nil || len(j.Versions) != 0 || j.PackGroup != "" || j.Restoring || j.StageID != "" || j.SwitchID != "" || j.ReacquireFolder != 0:
			row.Reason = "Protected ownership or version history"
		case err != nil || changed.IsZero() || now.Before(changed.Add(time.Duration(days)*24*time.Hour)):
			row.Reason = fmt.Sprintf("Keep for %d days", days)
		case f.Device != device:
			row.Reason = "Changed, linked or unverifiable file"
		default:
			row.Eligible = true
			row.Reason = "Eligible after ownership check"
		}
		out = append(out, cleanupCandidate{row, pendingCleanup{id, j.Display.Revision, f}, media, changed})
	}
	slices.SortFunc(out, func(a, b cleanupCandidate) int {
		return cmp.Or(a.changed.Compare(b.changed), strings.Compare(a.RetentionItem.ID, b.RetentionItem.ID))
	})
	return out
}

func (s *Service) cleanupSnapshot(in *contract.RetentionWrite, save bool, dev uint64) (cleanupState, []cleanupCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.state.Cleanup
	p := c.policy()
	if in != nil {
		if !validCleanup(in.Policy) {
			return cleanupState{}, nil, failure(400, "Review the cleanup limits, requester rules and protected titles.")
		}
		if in.Policy.Revision != p.Revision {
			return cleanupState{}, nil, failure(412, "Cleanup settings changed. Reload before saving.")
		}
		if save && in.Policy.Enabled && (!in.Confirm || s.roots.remote == "" || s.path == "" || c.Interrupted != "") {
			return cleanupState{}, nil, failure(409, "Verify storage, review pending work and confirm automatic cleanup.")
		}
		if !reflect.DeepEqual(p, in.Policy) {
			p = in.Policy
			c = cleanupState{Policy: p, Message: "Policy changed. Earlier removals cancelled."}
			if save {
				c.Policy.Revision++
				p = c.Policy
				next := s.state
				next.Cleanup = c
				if err := s.commit(next); err != nil {
					return cleanupState{}, nil, err
				}
			}
		}
	}
	c.Policy = p
	return c, s.state.candidates(p, time.Now(), dev, ""), nil
}

func (s *Service) cleanupReport(ctx context.Context, in *contract.RetentionWrite, save bool) (contract.RetentionReport, error) {
	dev, used, known := processing.LibraryUsage(s.roots.library)
	// Snapshot job generations before reading samples on potentially sleeping disks.
	c, candidates, err := s.cleanupSnapshot(in, save, dev)
	if err != nil {
		return contract.RetentionReport{}, err
	}
	p := c.Policy
	s.checkViewing(ctx, p.WatchDays, candidates)
	report := contract.RetentionReport{Policy: p, Items: []contract.RetentionItem{}, StorageKnown: known, UsedPercent: used, Message: c.Message}
	if !c.Last.IsZero() {
		report.LastCheck = c.Last.UTC().Format(time.RFC3339Nano)
	}
	count := 0
	for _, candidate := range candidates {
		item := candidate.RetentionItem
		if item.Eligible {
			switch {
			case !known || used < p.Threshold:
				item.Reason = "Below threshold or storage unavailable"
				item.Eligible = false
			case count >= p.Limit:
				item.Reason = "Outside batch limit"
				item.Eligible = false
			case !candidate.pendingCleanup.File.Removable(s.roots.library):
				item.Reason = "Changed, linked or unverifiable file"
				item.Eligible = false
			default:
				count++
			}
		}
		if slices.Contains(c.Pending, candidate.pendingCleanup) {
			item.RemoveAfter = c.Due.UTC().Format(time.RFC3339Nano)
		}
		report.Items = append(report.Items, item)
	}
	return report, nil
}

func (s *Service) registerCleanup(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	for _, method := range []string{"GET", "POST", "PUT"} {
		register(method+" /v1/storage/retention", true, func(w http.ResponseWriter, r *http.Request, _ actor) {
			var in *contract.RetentionWrite
			if method != "GET" {
				in = &contract.RetentionWrite{}
				if err := decode(w, r, in); err != nil {
					response(w, nil, err)
					return
				}
			}
			out, err := s.cleanupReport(r.Context(), in, method == "PUT")
			response(w, out, err)
		})
	}
}

func (s *Service) cleanupWorker(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			run, cancel := context.WithTimeout(ctx, 2*time.Minute)
			s.checkCleanup(run, time.Now().UTC(), processing.LibraryUsage)
			cancel()
		case <-ctx.Done():
			return
		}
	}
}

type usageCheck func(string) (uint64, int, bool)

func (s *Service) checkCleanup(ctx context.Context, now time.Time, usage usageCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.state.Cleanup
	if !c.Policy.Enabled || c.Interrupted != "" || s.path == "" || s.roots.remote == "" || ctx.Err() != nil {
		return
	}
	persist := func(message string) bool {
		c.Last = now
		c.Message = message
		next := s.state
		next.Cleanup = c
		return s.commit(next) == nil
	}
	dev, used, known := usage(s.roots.library)
	if !known || used < c.Policy.Threshold {
		if len(c.Pending) > 0 {
			c.Pending = nil
			c.Due = time.Time{}
			persist("Cleanup cancelled. Disk pressure cleared or capacity is unknown.")
		}
		return
	}
	if len(c.Pending) == 0 {
		rows := s.state.candidates(c.Policy, now, dev, "")
		s.mu.Unlock()
		s.checkViewing(ctx, c.Policy.WatchDays, rows)
		for _, row := range rows {
			if ctx.Err() != nil {
				break
			}
			if row.Eligible && row.pendingCleanup.File.Removable(s.roots.library) {
				c.Pending = append(c.Pending, row.pendingCleanup)
			}
			if len(c.Pending) == c.Policy.Limit {
				break
			}
		}
		s.mu.Lock()
		if ctx.Err() != nil || s.state.Cleanup.Policy.Revision != c.Policy.Revision {
			return
		}
		if len(c.Pending) > 0 {
			c.Due = now.Add(24 * time.Hour)
			persist("Scheduled for review. Protect a title or disable cleanup to cancel.")
		}
		return
	}
	if now.Before(c.Due) {
		return
	}
	// Each deletion rechecks capacity, exact job generation, request, ownership,
	// and the active policy after the external manager check returns.
	removed := 0
	for len(c.Pending) > 0 && ctx.Err() == nil {
		current := c.Pending[0]
		c.Pending = c.Pending[1:]
		candidates := s.state.candidates(c.Policy, now, dev, current.ID)
		idx := slices.IndexFunc(candidates, func(v cleanupCandidate) bool { return v.Eligible && v.pendingCleanup == current })
		if idx < 0 {
			continue
		}
		check := s.state.Jobs[current.ID]
		check.Installed = &installedRelease{File: current.File}
		check.Upgrade = true
		rev := c.Policy.Revision
		s.mu.Unlock()
		clear := current.File.Removable(s.roots.library) && s.monitorAvailability(ctx, candidates[idx].media, check) == "no_match"
		if clear {
			s.checkViewing(ctx, c.Policy.WatchDays, candidates)
			clear = candidates[idx].Eligible
		}
		s.mu.Lock()
		if s.state.Cleanup.Policy.Revision != rev {
			return
		}
		if !clear || ctx.Err() != nil {
			continue
		}
		d, percent, ok := usage(s.roots.library)
		if !ok || d != dev || percent < c.Policy.Threshold {
			break
		}
		if !slices.ContainsFunc(s.state.candidates(c.Policy, now, d, current.ID), func(v cleanupCandidate) bool {
			return v.Eligible && v.pendingCleanup == current && v.Requester == candidates[idx].Requester && v.changed.Equal(candidates[idx].changed) && v.Key == candidates[idx].Key
		}) {
			continue
		}
		if !current.File.Removable(s.roots.library) || ctx.Err() != nil {
			continue
		}
		op, err := ident.NewV7()
		if err != nil {
			return
		}
		c.Interrupted = op
		if !persist("Removal started. If interrupted, inspect the library before disabling and reviewing cleanup again.") {
			return
		}
		if processing.Retire(s.roots.library, current.File, op) != nil {
			persist("Cleanup stopped. File or storage changed. Inspect the library before disabling and reviewing cleanup again.")
			return
		}
		j := s.state.Jobs[current.ID]
		j.Published = nil
		j.Display.Status = "cancelled"
		j.Display.Message = "Removed by the library retention policy. Download left untouched."
		j.Display.Revision++
		j.Display.UpdatedAt = now.UTC().Format(time.RFC3339Nano)
		next := s.state
		putJob(&next, current.ID, j)
		c.Interrupted = ""
		c.Message = "Removed a verified library file."
		next.Cleanup = c
		if s.commit(next) != nil {
			return
		}
		removed++
	}
	c.Pending = nil
	c.Due = time.Time{}
	persist(fmt.Sprintf("Last batch removed %d files. Changed or unverified files were skipped.", removed))
	if removed > 0 && s.catalog != nil {
		s.mu.Unlock()
		s.catalog.invalidateInventory(ctx)
		s.mu.Lock()
	}
}
