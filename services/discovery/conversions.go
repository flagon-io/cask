package discovery

import (
	"cmp"
	"context"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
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
	out.Encoder = s.state.Encoder
	if out.Encoder == "" {
		out.Encoder = "cpu"
	}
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
		out.Items = append(out.Items, contract.ConversionItem{MaxOutputGiB: j.MaxOutputGiB, Progress: progress, Title: r.Media.Title, Year: r.Media.Year, Mode: j.ImportMode, Status: j.Display.Status, Message: j.Display.Message, UpdatedAt: j.Display.UpdatedAt})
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

func validEncoder(name string) bool {
	return name == "" || name == "cpu" || name == "nvenc" || name == "vaapi"
}

func (s *Service) setEncoder(ctx context.Context, in contract.EncoderWrite) (contract.ConversionQueue, error) {
	var empty contract.ConversionQueue
	if !validEncoder(in.Encoder) || in.Encoder == "" {
		return empty, failure(400, "Choose a supported video encoder.")
	}
	s.mu.Lock()
	if in.Revision != s.state.Conversions.Revision {
		s.mu.Unlock()
		return empty, failure(412, "Queue changed. Review the current encoder.")
	}
	if s.testingEncoder {
		s.mu.Unlock()
		return empty, failure(409, "Another encoder test is running.")
	}
	s.testingEncoder = true
	s.mu.Unlock()
	passed := processing.TestEncoderAccess(ctx, in.Encoder)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.testingEncoder = false
	if !passed || ctx.Err() != nil {
		return empty, failure(409, "Sample encode failed. Check FFmpeg, drivers and device access. Encoder selection unchanged.")
	}
	if in.Revision != s.state.Conversions.Revision {
		return empty, failure(412, "Queue changed during testing. Review the current encoder.")
	}
	if s.state.Encoder != in.Encoder {
		next := s.state
		next.Encoder = in.Encoder
		next.Conversions.Revision++
		if err := s.commit(next); err != nil {
			return empty, err
		}
	}
	return s.conversionsLocked(), nil
}
