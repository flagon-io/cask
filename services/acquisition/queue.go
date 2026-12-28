package acquisition

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Queue keeps the original per-client response bound for existing consumers.
func (s *Service) Queue(ctx context.Context) (contract.AcquisitionTransferOverview, error) {
	return s.queuePage(ctx, 0, 0, "", "")
}

func (s *Service) queuePage(ctx context.Context, limit, offset int, query, observed string) (contract.AcquisitionTransferOverview, error) {
	var out contract.AcquisitionTransferOverview
	if limit < 0 || limit > 100 || offset < 0 || offset > 60000 || utf8.RuneCountInString(query) > 200 || len(observed) > 64 || limit == 0 && (offset != 0 || query != "" || observed != "") {
		return out, fail(400, "Invalid transfer filters or page")
	}
	snapshot, err := s.queueSnapshot(ctx, observed)
	if err != nil {
		return out, err
	}
	out.ObservedAt = snapshot.ObservedAt
	out.Sources = slices.Clone(snapshot.Sources)
	out.Items = []contract.AcquisitionTransfer{}
	if limit == 0 {
		counts := map[string]int{}
		for _, item := range snapshot.Items {
			if counts[item.ConnectionID] < 100 {
				out.Items = append(out.Items, item)
				counts[item.ConnectionID]++
			}
		}
		for i, source := range out.Sources {
			if source.Count > 100 {
				out.Sources[i].Count = 100
				out.Sources[i].Truncated = true
			}
		}
		return out, nil
	}
	terms := strings.Fields(strings.ToLower(query))
	total := 0
	// An administrator following a direct link should never see an unrelated
	// row merely because its title contains the reference.
	exact := receiptKey.MatchString(query)
	for _, item := range snapshot.Items {
		if exact && item.ID != query {
			continue
		}
		if !exact && len(terms) > 0 {
			text := strings.ToLower(strings.Join([]string{item.Title, item.Label, item.SourceName, item.Status, item.ID}, " "))
			if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(text, term) }) {
				continue
			}
		}
		if total >= offset && len(out.Items) < limit {
			out.Items = append(out.Items, item)
		}
		total++
	}
	out.Total = &total
	return out, nil
}
