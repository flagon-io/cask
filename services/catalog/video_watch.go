package catalog

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"
)

// A directory event is a hint to reconcile the complete inventory. Never
// infer a missing video, trigger a download or trust a path from the event.
type directoryWatch interface {
	add(*os.File) error
	changed() (bool, error)
	close()
}

type videoWatch struct {
	dirs directoryWatch
}

func (w *videoWatch) stop() {
	if w.dirs != nil {
		w.dirs.close()
		w.dirs = nil
	}
}

func (w *videoWatch) observe(dir *os.File) {
	if w.dirs != nil && w.dirs.add(dir) != nil {
		// Partial coverage would make an "active" indication misleading.
		w.stop()
	}
}

func (s *Service) RunVideoChecks(ctx context.Context) {
	if s.library == "" || s.configPath == "" {
		return
	}
	s.runVideoChecks(ctx, 5*time.Second, 15*time.Minute, newDirectoryWatch)
}

// The worker owns the descriptor. A full rescan after each burst rearms
// the watches, including directories added, renamed or moved during a scan.
// The periodic scan covers silent mounts and kernel watch limits.
func (s *Service) runVideoChecks(ctx context.Context, batch, refresh time.Duration, open func() directoryWatch) {
	var watch videoWatch
	defer watch.stop()
	for ctx.Err() == nil {
		watch.stop()
		if _, err := os.Stat(s.videoIndexPath()); !errors.Is(err, os.ErrNotExist) {
			if err := s.checkVideoSchedule(ctx, &watch, open); err != nil && ctx.Err() == nil {
				slog.Warn("Could not refresh the video file index")
			} else if ctx.Err() == nil {
				if err := s.scheduledStreams(ctx); err != nil && ctx.Err() == nil {
					slog.Warn("Could not inspect indexed videos")
				}
			}
		}
		deadline := time.NewTimer(refresh)
		var events <-chan time.Time
		var tick *time.Ticker
		if watch.dirs != nil {
			tick = time.NewTicker(batch)
			events = tick.C
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				break wait
			case <-s.videoReschedule:
				break wait
			case <-deadline.C:
				break wait
			case <-events:
				if changed, err := watch.dirs.changed(); changed || err != nil {
					break wait
				}
			}
		}
		deadline.Stop()
		if tick != nil {
			tick.Stop()
		}
	}
}
