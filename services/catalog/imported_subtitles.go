package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/flagon-io/cask/services/catalog/contract"
)

var errInvalidCues = errors.New("Choose valid UTF-8 SRT or WebVTT captions up to 512 KiB with a language and supported track type")
var errCaptionConflict = errors.New("An imported track already uses this language and type. Review the existing track before replacing it")
var errStaleSubtitle = errors.New("The original track changed or was removed. Reopen this title and review it again")
var errCaptionLimit = errors.New("Each video can have up to 16 imported tracks")
var errCaptionStore = errors.New("Cannot access Cask subtitle storage")
var errSubtitleCoverage = errors.New("Cannot confirm this episode still needs the requested track. Check subtitles again")

// The playback file is already open and identity-checked by the handler.
// Check external tracks immediately before the write. Imported tracks are
// checked inside the transaction so concurrent imports cannot fill one gap twice.
func (s *Service) checkEpisodeUpload(ctx context.Context, v *localVideo, file *os.File, in contract.SubtitleUpload) error {
	plan := contract.SubtitlePlan{Language: in.Language, Kind: in.MissingKind}
	if in.ReplaceID != "" || !subtitleLanguage.MatchString(in.Language) ||
		!coversSubtitle(contract.PlaybackSubtitle{Language: in.Language, Variant: in.Variant}, plan) {
		return errInvalidCues
	}
	if v.track.Episode == 0 || v.track.EpisodeEnd != 0 && v.track.EpisodeEnd != v.track.Episode {
		return errSubtitleCoverage
	}
	format, err := v.probe(ctx, file)
	if err != nil || format.Video == "" {
		return errSubtitleCoverage
	}
	sidecars, _ := v.subtitles(s.library, "")
	if subtitleScanIncomplete(sidecars, format.Subtitles, nil) {
		return errSubtitleCoverage
	}
	for _, group := range [][]contract.PlaybackSubtitle{sidecars, format.Subtitles} {
		for _, track := range group {
			if coversSubtitle(track, plan) {
				return errSubtitleCoverage
			}
		}
	}
	return nil
}

// Normalize before comparing so retries and equivalent SRT and WebVTT files
// reuse one track. The ID binds removal to the exact reviewed text and video.
func (s *Service) importSubtitle(ctx context.Context, video string, in contract.SubtitleUpload) (contract.PlaybackSubtitle, error) {
	return s.saveSubtitle(ctx, video, in, "")
}
func (s *Service) saveSubtitle(ctx context.Context, video string, in contract.SubtitleUpload, selection string) (contract.PlaybackSubtitle, error) {
	return s.saveSubtitleJob(ctx, video, in, selection, "", "", subtitleOrigin{})
}

func (s *Service) saveSubtitleJob(ctx context.Context, video string, in contract.SubtitleUpload, selection, jobID, automaticScope string, origin subtitleOrigin) (contract.PlaybackSubtitle, error) {
	var none contract.PlaybackSubtitle
	if !subtitleLanguage.MatchString(in.Language) || !slices.Contains([]string{"", "sdh", "cc", "forced"}, in.Variant) {
		return none, errInvalidCues
	}
	body := subtitleVTT(in.Text)
	if body == "" {
		return none, errInvalidCues
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{"cask-vtt", video, in.Language, in.Variant, body}, "\x00"))))
	track := contract.PlaybackSubtitle{ID: id, Language: in.Language, Variant: in.Variant, Imported: true, Format: "vtt"}
	db, err := s.progressStore()
	if err != nil {
		return none, errCaptionStore
	}
	anchor := subtitleAnchor(origin.video)
	var sample string
	if anchor != "" {
		sample = s.subtitleSample(origin.video)
		if sample == "" {
			return none, errStaleSubtitle
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return none, errCaptionStore
	}
	defer tx.Rollback()
	var total int
	var existing string
	if err := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(max(CASE WHEN language=? AND variant=? THEN id END),'')
 FROM imported_subtitles WHERE video=?`, in.Language, in.Variant, video).Scan(&total, &existing); err != nil {
		return none, errCaptionStore
	}
	switch {
	case existing != "" && in.ReplaceID == "":
		var previous string
		if err := tx.QueryRowContext(ctx, "SELECT vtt FROM imported_subtitles WHERE video=? AND id=?", video, existing).Scan(&previous); err != nil {
			return none, errCaptionStore
		}
		if previous != body {
			return none, errCaptionConflict
		}
		track.ID = existing
		return track, nil
	case existing == id && automaticScope == "":
		return track, nil
	case in.ReplaceID != "":
		if existing != in.ReplaceID {
			return none, errStaleSubtitle
		}
		if automaticScope != "" {
			var eligible bool
			if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM subtitle_origin WHERE video=? AND track=? AND score<100 AND provider_file!=?)", video, existing, origin.candidate.FileID).Scan(&eligible) != nil || !eligible || origin.candidate.MatchScore != 100 {
				return none, errStaleSubtitle
			}
		}
		// Remove only the reviewed row in this transaction. A failed insert also
		// rolls back the receipt cleanup performed by the delete trigger.
		if _, err := tx.ExecContext(ctx, `DELETE FROM imported_subtitles WHERE video=? AND id=?`, video, existing); err != nil {
			return none, errCaptionStore
		}
	case total >= 16:
		return none, errCaptionLimit
	}
	if in.MissingKind != "" {
		tracks, err := readImportedTracks(ctx, tx, video)
		if err != nil {
			return none, errCaptionStore
		}
		plan := contract.SubtitlePlan{Language: in.Language, Kind: in.MissingKind}
		for _, current := range tracks {
			if coversSubtitle(current, plan) {
				return none, errSubtitleCoverage
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO imported_subtitles(video,id,language,variant,vtt) VALUES(?,?,?,?,?)`, video, id, in.Language, in.Variant, body); err != nil {
		return none, errCaptionStore
	}
	if anchor != "" {
		result, err := tx.ExecContext(ctx, `INSERT INTO subtitle_identity(video,anchor,sample) VALUES(?,?,?)
 ON CONFLICT(video) DO UPDATE SET sample=excluded.sample WHERE anchor=excluded.anchor AND sample=excluded.sample`, video, anchor, sample)
		if err != nil {
			return none, errCaptionStore
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return none, errStaleSubtitle
		}
	}
	if c := origin.candidate; c.FileID > 0 {
		if _, err := tx.ExecContext(ctx, "INSERT INTO subtitle_origin(video,track,provider_file,score) VALUES(?,?,?,?)", video, id, c.FileID, c.MatchScore); err != nil {
			return none, errCaptionStore
		}
	}
	if selection != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO subtitle_downloads(video,selection,track) VALUES(?,?,?)`, video, selection, id); err != nil {
			return none, errCaptionStore
		}
	}
	if jobID != "" {
		result, err := tx.ExecContext(ctx, `UPDATE subtitle_jobs SET status='imported',message='Imported an exact release match.'
 WHERE id=? AND video=? AND selection=? AND status='review'`, jobID, video, selection)
		if err != nil {
			return none, errCaptionStore
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return none, errCaptionStore
		}
	}
	if automaticScope != "" {
		result, err := tx.ExecContext(ctx, `UPDATE subtitle_auto_checks SET status='imported',message=? WHERE scope=? AND video=? AND selection=? AND status='review'`, origin.message, automaticScope, video, selection)
		if err != nil {
			return none, errCaptionStore
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return none, errCaptionStore
		}
	}
	if tx.Commit() != nil {
		return none, errCaptionStore
	}
	return track, nil
}

func (s *Service) importedTracks(ctx context.Context, video string) ([]contract.PlaybackSubtitle, error) {
	db, err := s.progressStore()
	if err != nil {
		return nil, errCaptionStore
	}
	return readImportedTracks(ctx, db, video)
}

func readImportedTracks(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, video string) ([]contract.PlaybackSubtitle, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,language,variant FROM imported_subtitles WHERE video=? ORDER BY language,variant`, video)
	if err != nil {
		return nil, errCaptionStore
	}
	defer rows.Close()
	var out []contract.PlaybackSubtitle
	for rows.Next() {
		t := contract.PlaybackSubtitle{Imported: true, Format: "vtt"}
		if err := rows.Scan(&t.ID, &t.Language, &t.Variant); err != nil {
			return nil, errCaptionStore
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) importedText(ctx context.Context, video, id string) (string, error) {
	db, err := s.progressStore()
	if err != nil {
		return "", errCaptionStore
	}
	var text string
	err = db.QueryRowContext(ctx, `SELECT vtt FROM imported_subtitles WHERE video=? AND id=?`, video, id).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return text, err
}

func (s *Service) removeSubtitle(ctx context.Context, video, id string) (contract.SubtitleRemoval, error) {
	db, err := s.progressStore()
	if err != nil {
		return contract.SubtitleRemoval{}, errCaptionStore
	}
	result, err := db.ExecContext(ctx, `DELETE FROM imported_subtitles WHERE video=? AND id=?`, video, id)
	if err != nil {
		return contract.SubtitleRemoval{}, errCaptionStore
	}
	n, err := result.RowsAffected()
	if err != nil {
		return contract.SubtitleRemoval{}, errCaptionStore
	}
	return contract.SubtitleRemoval{Removed: n == 1}, nil
}

func (s *Service) registerSubtitleChanges(register func(string, func(http.ResponseWriter, *http.Request, snapshot, string))) {
	change := func(w http.ResponseWriter, r *http.Request, d snapshot, _ string) {
		if r.Header.Get("X-Cask-Admin") != "true" {
			http.Error(w, "Forbidden", 403)
			return
		}
		video := r.PathValue("id")
		v := d.files[video]
		if v == nil {
			http.NotFound(w, r)
			return
		}
		f, err := v.open(s.library)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		var out any
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/subtitle-download") {
			var in contract.SubtitleDownload
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
			dec.DisallowUnknownFields()
			if !downloadsEnabled() {
				http.Error(w, "Forbidden", 403)
				return
			}
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !validDownload(in) {
				err = errSelection
			} else {
				out, err = s.downloadSubtitle(r.Context(), http.DefaultTransport, v, in)
			}
		} else if r.Method == http.MethodDelete {
			out, err = s.removeSubtitle(r.Context(), video, r.PathValue("track"))
		} else {
			var in contract.SubtitleUpload
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				err = errInvalidCues
			} else if in.MissingKind == "" {
				out, err = s.saveSubtitleJob(r.Context(), video, in, "", "", "", subtitleOrigin{video: v})
			} else if err = s.checkEpisodeUpload(r.Context(), v, f, in); err == nil {
				out, err = s.saveSubtitleJob(r.Context(), video, in, "", "", "", subtitleOrigin{video: v})
			}
		}
		if err == nil {
			connectionResponse(w, out, nil)
			return
		}
		status := 422
		switch err {
		case errCaptionConflict, errStaleSubtitle, errCaptionLimit, errSelection, errDownloadBusy, errSubtitleCoverage:
			status = 409
		case errCaptionStore:
			status = 503
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
	}
	register("POST /v1/playback/files/{id}/subtitle-download", change)
	register("POST /v1/playback/files/{id}/subtitles", change)
	register("DELETE /v1/playback/files/{id}/subtitles/{track}", change)
}
