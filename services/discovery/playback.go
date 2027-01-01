package discovery

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) watchMovie(a actor, id string) (contract.MovieWatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.state.Requests {
		if r.ID != id || r.Media.Kind != "movie" || (!a.admin && r.RequestedBy != a.subject) {
			continue
		}
		out := contract.MovieWatch{State: r.Status}
		if r.Status == "approved" {
			if f := s.withFulfillmentLocked(r).Fulfillment; f != nil {
				out.State, out.Message, out.Transfer, out.Progress = f.Status, f.Message, f.PreviewID, f.Progress
				watchDetails(&out, s.state.Jobs[r.ID], r.Media, time.Now().UTC())
				if f.SpaceHold {
					out.State = "space_hold"
				}
			}
		}
		return out, nil
	}
	return contract.MovieWatch{}, failure(404, "Movie request unavailable")
}

// Queue the exact generation alongside the publication commit. No title or
// filename guess can redirect a viewer to another cut of the same movie.
func (st *state) queuePlaybackLink(transfer string, j *fulfillmentJob) {
	if transfer == "" || j.Published == nil || j.MovieSet != nil {
		return
	}
	f := j.Published.Library
	if f.Path == "" || f.Size <= 0 || f.Sample == "" {
		return
	}
	link := catalog.PlaybackLink{Transfer: transfer, Video: catalog.PlaybackFileID(f.Path, f.Size, f.Modified)}
	if !slices.Contains(st.PlaybackLinks, link) {
		st.PlaybackLinks = append(slices.Clone(st.PlaybackLinks), link)
	}
}

func (s *Service) flushPlaybackLink(ctx context.Context) (bool, error) {
	s.mu.Lock()
	if len(s.state.PlaybackLinks) == 0 || s.catalog == nil {
		s.mu.Unlock()
		return false, nil
	}
	link := s.state.PlaybackLinks[0]
	s.mu.Unlock()
	var reply catalog.PlaybackLink
	c := s.catalog
	err := c.callDelegation(ctx, c.client, c.target.JoinPath("link-transfer"), http.MethodPost, link, &reply)
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	if len(next.PlaybackLinks) == 0 || next.PlaybackLinks[0] != link {
		return false, nil
	}
	next.PlaybackLinks = slices.Clone(next.PlaybackLinks[1:])
	if err != nil || reply != link {
		// Rotate failures so one unavailable transfer cannot starve other viewers.
		if len(next.PlaybackLinks) > 0 {
			next.PlaybackLinks = append(next.PlaybackLinks, link)
			if err := s.commit(next); err != nil {
				return false, err
			}
		}
		return false, failure(503, "Cannot link transfer progress")
	}
	return true, s.commit(next)
}

func (s *Service) playbackLinkWorker(ctx context.Context) {
	for ctx.Err() == nil {
		moved, err := s.flushPlaybackLink(ctx)
		delay := 2 * time.Second
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("transfer playback progress is pending, retrying")
			}
			delay = time.Minute + time.Duration(rand.IntN(15))*time.Second
		} else if moved {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
