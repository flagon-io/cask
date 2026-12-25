package discovery

import (
	"cmp"
	"github.com/flagon-io/cask/services/discovery/contract"
	"slices"
	"strings"
)

func (j fulfillmentJob) conversion() bool {
	return j.ImportMode == "transcode" || j.ImportMode == "selective"
}

func (s *Service) conversions() contract.ConversionQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conversionsLocked()
}

func (s *Service) conversionsLocked() contract.ConversionQueue {
	out := contract.ConversionQueue{ConversionSettings: s.state.Conversions, Serialized: s.state.Reserve.GiB > 0, Items: []contract.ConversionItem{}}
	rank := map[string]int{"importing": 0, "waiting": 1, "import_failed": 2, "imported": 3}
	for _, r := range s.state.Requests {
		j := s.state.Jobs[r.ID]
		if r.Status != "approved" || !j.conversion() {
			continue
		}
		switch j.Display.Status {
		case "importing":
			out.Active++
		case "waiting":
			out.Waiting++
		case "import_failed":
			out.Failed++
		case "imported":
			out.Completed++
		default:
			continue
		}
		var progress *contract.ConversionProgress
		if r.ID == s.conversionID && j.Display.Status == "importing" {
			progress = s.conversionProgress
		}
		out.Items = append(out.Items, contract.ConversionItem{Progress: progress, Title: r.Media.Title, Year: r.Media.Year, Mode: j.ImportMode, Status: j.Display.Status, Message: j.Display.Message, UpdatedAt: j.Display.UpdatedAt})
	}
	slices.SortStableFunc(out.Items, func(a, b contract.ConversionItem) int {
		if x := cmp.Compare(rank[a.Status], rank[b.Status]); x != 0 {
			return x
		}
		return strings.Compare(b.UpdatedAt, a.UpdatedAt)
	})
	out.Items = out.Items[:min(len(out.Items), 50)]
	return out
}

func (s *Service) setConversions(in contract.ConversionSettings) (contract.ConversionQueue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Revision != s.state.Conversions.Revision {
		return contract.ConversionQueue{}, failure(412, "Conversion settings changed. Review the refreshed queue.")
	}
	if in.Paused != s.state.Conversions.Paused {
		next := s.state
		next.Conversions = in
		next.Conversions.Revision++
		if err := s.commit(next); err != nil {
			return contract.ConversionQueue{}, err
		}
	}
	return s.conversionsLocked(), nil
}
