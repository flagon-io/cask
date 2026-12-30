package discovery

import (
	"slices"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func validQuota(q *contract.RequestQuota) bool {
	return q == nil || q.Days >= 1 && q.Days <= 365 && q.Movies >= 0 && q.Movies <= maxRequests && q.Series >= 0 && q.Series <= maxRequests
}
func clonePolicy(p contract.RequestPolicy) contract.RequestPolicy {
	clone := func(q *contract.RequestQuota) *contract.RequestQuota {
		if q == nil {
			return nil
		}
		v := *q
		return &v
	}
	p.Quota = clone(p.Quota)
	p.Grants = append([]contract.RequestGrant{}, p.Grants...)
	for i := range p.Grants {
		p.Grants[i].Quota = clone(p.Grants[i].Quota)
	}
	return p
}

// Called under the same lock as the request, fulfillment job and outbox
// commit. Collection requests count titles already staged in the batch.
func memberUsage(st *state, a actor, now time.Time) []contract.QuotaUsage {
	if a.admin {
		return nil
	}
	q := st.Policy.Quota
	for _, g := range st.Policy.Grants {
		if g.Subject == a.subject && g.Quota != nil {
			q = g.Quota
			break
		}
	}
	if q == nil {
		return nil
	}
	var result []contract.QuotaUsage
	window := time.Duration(q.Days) * 24 * time.Hour
	for _, kind := range []string{"movie", "series"} {
		limit := q.Movies
		if kind == "series" {
			limit = q.Series
		}
		if limit == 0 {
			continue
		}
		var times []time.Time
		for _, r := range st.Requests {
			if r.RequestedBy != a.subject || r.Media.Kind != kind || (r.Status != "pending" && r.Status != "approved") {
				continue
			}
			created, err := time.Parse(time.RFC3339Nano, r.CreatedAt)
			if err == nil && created.After(now.Add(-window)) {
				times = append(times, created)
			}
		}
		usage := contract.QuotaUsage{Kind: kind, Limit: limit, Used: len(times), Days: q.Days}
		slices.SortFunc(times, time.Time.Compare)
		for i := max(0, len(times)-limit); i < len(times) && len(usage.Openings) < 20; i++ {
			usage.Openings = append(usage.Openings, times[i].Add(window).UTC().Format(time.RFC3339Nano))
		}
		if usage.Used >= limit {
			usage.NextSlot = times[len(times)-limit].Add(window).UTC().Format(time.RFC3339Nano)
		}
		result = append(result, usage)
	}
	return result
}
