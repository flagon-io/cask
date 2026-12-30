package catalog

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func coversSubtitle(t contract.PlaybackSubtitle, plan contract.SubtitlePlan) bool {
	actual, want := medianame.NormalizeLanguage(t.Language), medianame.NormalizeLanguage(plan.Language)
	if actual != want && !strings.HasPrefix(actual, want+"-") {
		return false
	}
	switch plan.Kind {
	case "full":
		return t.Variant != "forced"
	case "accessible":
		return t.Variant == "sdh" || t.Variant == "cc"
	case "forced":
		return t.Variant == "forced"
	}
	return false
}

func (s *Service) checkSubtitle(ctx context.Context, plan contract.SubtitlePlan) (*localVideo, bool, error) {
	return s.checkSubtitleExcept(ctx, plan, "")
}

func (s *Service) checkSubtitleExcept(ctx context.Context, plan contract.SubtitlePlan, replace string) (*localVideo, bool, error) {
	d, err := s.inventory(ctx)
	if err != nil {
		return nil, false, err
	}
	v := d.files[plan.Video]
	if v == nil || !searchable(v) || subtitleScope(v, plan.Language, plan.Kind) != plan.ScheduleKey {
		return nil, false, errSelection
	}
	f, err := v.open(s.library)
	if err != nil {
		return nil, false, errSelection
	}
	defer f.Close()
	format, err := v.probe(ctx, f)
	if err != nil || format.Video == "" {
		return nil, false, errSelection
	}
	sidecars, _ := v.subtitles(s.library, "")
	imported, err := s.importedTracks(ctx, v.track.ID)
	if err != nil {
		return nil, false, err
	}
	if replace != "" {
		i := slices.IndexFunc(imported, func(t contract.PlaybackSubtitle) bool { return t.ID == replace && coversSubtitle(t, plan) })
		if i < 0 {
			return nil, false, errSelection
		}
		imported = slices.Delete(imported, i, i+1)
	}
	for _, tracks := range [][]contract.PlaybackSubtitle{format.Subtitles, sidecars, imported} {
		for _, track := range tracks {
			if coversSubtitle(track, plan) {
				return v, true, nil
			}
		}
	}
	// A failed or truncated inventory is not evidence of a missing track.
	if subtitleScanIncomplete(sidecars, format.Subtitles, imported) {
		return nil, false, errSelection
	}
	return v, false, nil
}

func subtitleScanIncomplete(sidecars, embedded, imported []contract.PlaybackSubtitle) bool {
	return sidecars == nil || len(sidecars) >= 16 || len(embedded) >= 32 || len(imported) >= 16
}

func (s *Service) RunSubtitleJobs(ctx context.Context) {
	if !downloadsEnabled() || s.library == "" {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		run, cancel := context.WithTimeout(ctx, 45*time.Second)
		if err := s.runSubtitleJob(run, http.DefaultTransport, time.Now().UTC()); err != nil && ctx.Err() == nil {
			slog.Warn("Scheduled subtitle check could not access its queue")
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) runSubtitleJob(ctx context.Context, transport http.RoundTripper, now time.Time) error {
	if !downloadsEnabled() || !s.subtitleDownloadMu.TryLock() {
		return nil
	}
	defer s.subtitleDownloadMu.Unlock()
	started := time.Now()
	db, err := s.progressStore()
	if err != nil {
		return err
	}
	j, err := readSubtitleJob(db.QueryRowContext(ctx, subtitleJobQuery+" WHERE status='pending' AND due<=? ORDER BY due,rowid LIMIT 1", now.Unix()))
	if errors.Is(err, sql.ErrNoRows) {
		return s.runSubtitleAutomation(ctx, db, transport, now.UTC())
	}
	if err != nil {
		return err
	}
	expires, err := time.Parse(time.RFC3339, j.Expires)
	if err != nil {
		return err
	}
	change := func(status, message string, delay time.Duration) error {
		due := now.Add(delay)
		if delay > 0 {
			due = due.Add(time.Duration(rand.IntN(300)) * time.Second)
		}
		if due.After(expires) {
			due = expires
		}
		_, err := db.ExecContext(ctx, `UPDATE subtitle_jobs SET status=?,message=?,due=?,checks=checks+1 WHERE id=? AND status='pending'`, status, message, due.Unix(), j.ID)
		return err
	}
	if !now.Before(expires) {
		return change("expired", "The seven-day search window ended.", 0)
	}
	check := func() (*localVideo, error) {
		v, covered, err := s.checkSubtitle(ctx, j.SubtitlePlan)
		if err != nil {
			return nil, change("review", "Could not verify the video, title match or existing tracks. Review the library.", 0)
		}
		if covered {
			return nil, change("covered", "An existing track meets the requirement.", 0)
		}
		return v, nil
	}
	v, err := check()
	if v == nil {
		return err
	}
	key := subtitleAPIKey()
	results, err := searchSubtitles(ctx, transport, key, v, j.Language, j.Kind)
	if err != nil {
		if j.Checks >= 12 {
			return change("review", "Repeated provider failures. Check account and quota.", 0)
		}
		return change("pending", "Search unavailable. Will retry without requesting a download.", time.Hour<<min(j.Checks, 4))
	}
	chosen, ambiguous := exactSubtitle(results)
	if ambiguous {
		return change("review", "Multiple or multipart exact results. Choose a release manually.", 0)
	}
	if chosen == nil {
		return change("pending", "No exact release match yet.", 24*time.Hour)
	}
	if v, err = check(); v == nil {
		return err
	}
	if !downloadsEnabled() || ctx.Err() != nil {
		return ctx.Err()
	}
	// Commit before the provider can charge quota. Cancellation wins until
	// this compare-and-set. Never repeat the POST on an ambiguous outcome.
	result, err := db.ExecContext(ctx, `UPDATE subtitle_jobs SET status='review',message='Download requested. Check tracks and quota before trying again.',selection=?,checks=checks+1 WHERE id=? AND status='pending' AND expires>?`, chosen.Selection, j.ID, now.Add(time.Since(started)).Unix())
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return nil
	}
	return s.importReservedSubtitle(ctx, transport, key, j.SubtitlePlan, *chosen, j.ID, "", subtitleUpdate{})
}

func exactSubtitle(results contract.SubtitleSearch) (*contract.SubtitleCandidate, bool) {
	var chosen *contract.SubtitleCandidate
	for i := range results.Results {
		c := &results.Results[i]
		if c.MatchScore != 100 {
			continue
		}
		if chosen != nil || c.FileID <= 0 || c.Selection == "" {
			return nil, true
		}
		chosen = c
	}
	return chosen, false
}

func (s *Service) importReservedSubtitle(ctx context.Context, transport http.RoundTripper, key string, plan contract.SubtitlePlan, chosen contract.SubtitleCandidate, jobID, automaticScope string, update subtitleUpdate) error {
	text, err := fetchSubtitle(ctx, transport, key, chosen.FileID)
	if err != nil {
		return nil
	}
	v, covered, err := s.checkSubtitleExcept(ctx, plan, update.track)
	if err != nil || covered {
		return nil
	}
	upload := contract.SubtitleUpload{Language: plan.Language, Text: text}
	if chosen.Forced {
		upload.Variant = "forced"
	} else if chosen.Accessible {
		upload.Variant = "sdh"
	}
	origin := subtitleOrigin{video: v, candidate: chosen, message: "Imported an exact release match."}
	if update.track != "" {
		if upload.Variant != update.variant || chosen.FileID == update.file {
			return nil
		}
		upload.ReplaceID = update.track
		origin.message = "Upgraded a provider track to an exact release match."
	}
	if update.sync && upload.Variant != "forced" {
		var note string
		upload.Text, note = s.alignSubtitle(ctx, v, text)
		origin.message += " " + note
	}
	if _, covered, err := s.checkSubtitleExcept(ctx, plan, update.track); err != nil || covered {
		return nil
	}
	_, err = s.saveSubtitleJob(ctx, plan.Video, upload, chosen.Selection, jobID, automaticScope, origin)
	if err == errCaptionStore {
		return err
	}
	return nil
}
