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
	out.CrossSeeding = s.cross != nil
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
	matches := func(id, title, label, category, source, status, ratioAction string, goal *contract.SeedingProgress) bool {
		if exact {
			return id == query
		}
		if len(terms) == 0 {
			return true
		}
		text := strings.ToLower(strings.Join([]string{title, label, category, source, status, id}, " "))
		return !slices.ContainsFunc(terms, func(term string) bool {
			switch term {
			case "goal:pending", "goal:risk", "goal:met", "goal:unknown":
				return goal == nil || term != "goal:"+goal.Status
			case "ratio:remove", "ratio:pause", "ratio:continue", "ratio:stop":
				return term != "ratio:"+ratioAction
			}
			return !strings.Contains(text, term)
		})
	}
	out.HistoryUnsaved = snapshot.HistoryUnsaved
	for _, change := range snapshot.History {
		if matches(change.ID, change.Title, change.Label, change.Category, change.SourceName, change.Status, change.RatioAction, change.SeedingGoal) {
			out.History = append(out.History, change)
			if len(out.History) == 50 {
				break
			}
		}
	}
	for _, item := range snapshot.Items {
		if !matches(item.ID, item.Title, item.Label, item.Category, item.SourceName, item.Status, item.RatioAction, item.SeedingGoal) {
			continue
		}
		if total >= offset && len(out.Items) < limit {
			out.Items = append(out.Items, item)
		}
		total++
	}
	out.Total = &total
	return out, nil
}
