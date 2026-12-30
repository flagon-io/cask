package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// A tick services an explicit per-file job first. Otherwise inspect a bounded
// portion of the library and perform at most one automatic provider search.
// The scan position survives restarts and advances even on missing matches.
func (s *Service) runSubtitleAutomation(ctx context.Context, db *sql.DB, transport http.RoundTripper, now time.Time) error {
	a, err := readSubtitleSettings(ctx, db, now)
	if err != nil || !a.Enabled || a.used >= a.DailyLimit {
		return err
	}
	d, err := s.inventory(ctx)
	if err != nil {
		return err
	}
	advance := func(cursor int, delay time.Duration, message string) error {
		_, err := db.ExecContext(ctx, "UPDATE subtitle_automation SET cursor=?,library_count=?,due=?,message=? WHERE singleton=1 AND revision=?", cursor, len(d.files), now.Add(delay).Unix(), message, a.Revision)
		return err
	}
	if a.due > now.Unix() && len(d.files) == a.count {
		return nil
	}
	if !slices.ContainsFunc(d.sources, func(src contract.Source) bool { return src.ID == localID && src.Status == "connected" }) {
		return advance(a.cursor, 5*time.Minute, "Local library unavailable. Will retry.")
	}
	videos := d.subtitleIndex()
	end := len(videos) * len(a.Rules)
	if a.cursor >= end {
		a.cursor = 0
	}
	// A scope binds a requirement to the exact local file and TMDB identity.
	// Never infer absence from an incomplete probe or retry a reserved POST.
	for i := a.cursor; i < end && i < a.cursor+12; i++ {
		item := videos[i/len(a.Rules)]
		v := d.files[item.Track.ID]
		if !item.Searchable || v == nil || a.Scope == "movies" && !strings.HasPrefix(v.providerID, "movie-") || a.Scope == "series" && !strings.HasPrefix(v.providerID, "series-") {
			continue
		}
		rule := a.Rules[i%len(a.Rules)]
		p := contract.SubtitlePlan{Video: item.Track.ID, Language: rule.Language, Kind: rule.Kind, ScheduleKey: subtitleScope(v, rule.Language, rule.Kind)}
		var skip bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM subtitle_auto_checks WHERE scope=? AND (provider_file>0 OR due>?))
 OR EXISTS(SELECT 1 FROM subtitle_jobs WHERE scope=? AND (status IN ('pending','review') OR (status='cancelled' AND expires>?)))`, p.ScheduleKey, now.Unix(), p.ScheduleKey, now.Unix()).Scan(&skip)
		if err != nil {
			return err
		}
		if skip {
			continue
		}
		update := subtitleUpdate{sync: a.AutoSync}
		if a.Upgrade {
			if err := s.findSubtitleUpgrade(ctx, db, v, p, &update); err != nil {
				return err
			}
		}
		current, covered, checkErr := s.checkSubtitleExcept(ctx, p, update.track)
		if covered {
			continue
		}
		title := item.Title
		if item.Track.Episode > 0 {
			title += fmt.Sprintf(" S%02dE%02d", item.Track.Season, item.Track.Episode)
		}
		if err := advance(i+1, 0, "Checking the library."); err != nil {
			return err
		}
		if checkErr != nil {
			return recordSubtitleCheck(ctx, db, p, title, now, "unavailable", "Could not verify the video or its existing subtitles. No search sent.")
		}
		return s.automaticSubtitleSearch(ctx, db, transport, a, current, p, title, now, update)
	}
	if a.cursor+12 >= end {
		return advance(0, 15*time.Minute, "Library pass complete. New files will be picked up automatically.")
	}
	return advance(a.cursor+12, 0, "Checking the library.")
}

func recordSubtitleCheck(ctx context.Context, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, p contract.SubtitlePlan, title string, now time.Time, status, message string) error {
	due := now.Add(24*time.Hour + time.Duration(rand.IntN(300))*time.Second)
	_, err := db.ExecContext(ctx, `INSERT INTO subtitle_auto_checks(scope,video,title,language,kind,checked,due,status,message)
 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(scope) DO UPDATE SET checked=excluded.checked,due=excluded.due,status=excluded.status,message=excluded.message
 WHERE subtitle_auto_checks.provider_file=0`, p.ScheduleKey, p.Video, title, p.Language, p.Kind, now.Unix(), due.Unix(), status, message)
	return err
}

func (s *Service) automaticSubtitleSearch(ctx context.Context, db *sql.DB, transport http.RoundTripper, a subtitleSettings, v *localVideo, p contract.SubtitlePlan, title string, now time.Time, update subtitleUpdate) error {
	// Charge before the GET, including timeouts. Day rollover, edits and
	// restarts cannot grant another allowance for the same UTC day.
	day := now.Format(time.DateOnly)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE subtitle_automation SET used=CASE WHEN day<? THEN 1 ELSE used+1 END,day=?
 WHERE singleton=1 AND revision=? AND (day<? OR (day=? AND used<?))`, day, day, a.Revision, day, day, a.DailyLimit)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return nil
	}
	if err = recordSubtitleCheck(ctx, tx, p, title, now, "searching", "Searching for an exact release match."); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	finish := func(status, msg string) error {
		return recordSubtitleCheck(ctx, db, p, title, now, status, msg)
	}
	key := subtitleAPIKey()
	results, err := searchSubtitles(ctx, transport, key, v, p.Language, p.Kind)
	if err != nil {
		return finish("unavailable", "Provider unavailable. Will check again after 24 hours.")
	}
	chosen, ambiguous := exactSubtitle(results)
	if ambiguous {
		return finish("review", "Multiple or multipart exact results. Choose a release manually.")
	}
	if chosen == nil {
		if update.track != "" {
			return finish("covered", "Kept the current track. No exact match yet.")
		}
		return finish("missing", "No exact release match. Will check again after 24 hours.")
	}
	if update.track != "" {
		variant := ""
		if chosen.Forced {
			variant = "forced"
		} else if chosen.Accessible {
			variant = "sdh"
		}
		if chosen.FileID == update.file || variant != update.variant {
			return finish("covered", "Kept the provider track. No different exact release of the same type.")
		}
	}
	_, covered, err := s.checkSubtitleExcept(ctx, p, update.track)
	if err != nil {
		return finish("unavailable", "The file or its existing tracks could not be verified.")
	}
	if covered {
		return finish("covered", "An existing track meets the requirement.")
	}
	if !downloadsEnabled() || ctx.Err() != nil {
		return finish("unavailable", "Downloads are paused.")
	}
	// A settings change or new one-file schedule during the GET wins. Keep
	// an uncertain charge visible indefinitely, including across rule edits.
	reserve, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer reserve.Rollback()
	result, err = reserve.ExecContext(ctx, `UPDATE OR IGNORE subtitle_auto_checks SET status='review',message='Download requested. Check tracks and quota before retrying manually.',selection=?,provider_file=?
 WHERE scope=? AND status='searching' AND provider_file=0
 AND EXISTS(SELECT 1 FROM subtitle_automation WHERE singleton=1 AND revision=?)
 AND NOT EXISTS(SELECT 1 FROM subtitle_jobs WHERE scope=? AND (status IN ('pending','review') OR (status='cancelled' AND expires>?)))`, chosen.Selection, chosen.FileID, p.ScheduleKey, a.Revision, p.ScheduleKey, now.Unix())
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		reserve.Rollback()
		return finish("review", "Settings changed, a separate schedule exists or this download was already requested.")
	}
	// A rename changes the public playback ID. Keep the charge pinned to
	// the underlying video even if the provider never returns a response.
	if anchor := subtitleAnchor(v); anchor != "" {
		res, err := reserve.ExecContext(ctx, "INSERT OR IGNORE INTO subtitle_auto_files(anchor,provider_file) VALUES(?,?)", anchor, chosen.FileID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			if _, err := reserve.ExecContext(ctx, "UPDATE subtitle_auto_checks SET message='Already requested for this video. Review the previous download before retrying manually.' WHERE scope=?", p.ScheduleKey); err != nil {
				return err
			}
			return reserve.Commit()
		}
	}
	if err := reserve.Commit(); err != nil {
		return err
	}
	return s.importReservedSubtitle(ctx, transport, key, p, *chosen, "", p.ScheduleKey, update)
}
