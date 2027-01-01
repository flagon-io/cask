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

// A player can open before the requested season has any episode jobs.
// Keep at most one short-lived hint for the metadata worker.
type seasonViewer struct {
	viewer  actor
	request string
	episode episodeNumber
	until   time.Time
}

func (s *Service) wakeSeason(a actor, r contract.Request, ep episodeNumber, now time.Time) {
	if s.state.streamPolicy(a.subject) != autoApprove || s.state.blocks(r.Media) {
		return
	}
	for _, f := range s.state.Following {
		if f.RequestID == r.ID && !f.All && !f.Paused && f.Series.SeasonNumber == ep.season && len(f.Known) == 0 && !f.Next.After(now) {
			select {
			case s.seasonWake <- seasonViewer{a, r.ID, ep, now.Add(15 * time.Second)}:
			default:
			}
			return
		}
	}
}

// Resolve canonical episode numbers within the approved request's scope.
// Reject overlapping monitors instead of guessing between two releases.
func (st state) episodeJob(r contract.Request, episode episodeNumber) (monitorRecord, bool) {
	var match monitorRecord
	count := 0
	for _, m := range st.Monitors {
		requestNumbers(r, m.Media, func(k episodeNumber) {
			if k == episode {
				match = m
				count++
			}
		})
	}
	return match, count == 1
}

func (s *Service) followRequest(a actor, id string, episode *episodeNumber, playing bool) (contract.MovieWatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.state.Requests {
		if r.ID != id || a.subject == "" || (!a.admin && r.RequestedBy != a.subject) {
			continue
		}
		m := r.Media
		if episode != nil {
			if m.Kind != "series" || episode.episode < 1 || episode.episode > 9999 || episode.season < 0 || episode.season > 999 ||
				r.Season == nil && episode.season == 0 || r.Season != nil && *r.Season != episode.season {
				break
			}
		} else if m.Kind != "movie" {
			break
		}
		out := contract.MovieWatch{State: r.Status}
		if r.Status != "approved" {
			return out, nil
		}
		if episode != nil {
			monitor, ok := s.state.episodeJob(r, *episode)
			if !ok {
				if playing {
					s.wakeSeason(a, r, *episode, time.Now().UTC())
				}
				out.State = "tracking"
				out.Message = "Waiting for episode tracking. Check the season and download rule if this continues."
				return out, nil
			}
			id, m = monitor.ID, monitor.Media
		}
		if f := s.withFulfillmentLocked(contract.Request{ID: id, Media: m}).Fulfillment; f != nil {
			out.State, out.Message, out.Transfer, out.Progress = f.Status, f.Message, f.PreviewID, f.Progress
			now := time.Now().UTC()
			watchDetails(&out, s.state.Jobs[id], m, now)
			if playing && f.Status == "monitoring" && !f.SpaceHold && !f.ReleaseHold && s.state.streamPolicy(a.subject) == autoApprove && !s.state.blocks(m) {
				s.noteWatching(id, now)
			}
			if f.SpaceHold {
				out.State = "space_hold"
			}
			if out.Transfer != "" && !s.state.mayPlayTransfer(a, out.Transfer) {
				out.Transfer = ""
				out.State = "stream_disabled"
				if s.state.streamPolicy(a.subject) == approvalRequired {
					out.State = "stream_approval"
				}
			}
		}
		return out, nil
	}
	return contract.MovieWatch{}, failure(404, "Request unavailable")
}

// A viewer starting a separate stream can join their confirmed download
// even when the indexer is down or the listing has disappeared.
func (st state) retainedTransfer(a actor, t contract.StreamTitle) string {
	var found string
	for _, r := range st.Requests {
		if r.Status != "approved" || r.RequestedBy != a.subject || r.Media.Kind != t.Kind || r.Media.TMDBID != t.TMDB {
			continue
		}
		id := r.ID
		if t.Kind == "series" {
			if !seasonRequested(r, t.Season) {
				continue
			}
			m, ok := st.episodeJob(r, episodeNumber{t.Season, t.Episode})
			if !ok {
				continue
			}
			id = m.ID
		}
		j := st.Jobs[id]
		switch j.Display.Status {
		case "submitted", "waiting", "importing":
			if validBinding.MatchString(j.Display.PreviewID) {
				if found != "" && found != j.Display.PreviewID {
					return ""
				}
				found = j.Display.PreviewID
			}
		}
	}
	return found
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
