package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

var (
	errSelection    = errors.New("This release no longer matches. Search again")
	errDownloadBusy = errors.New("Another download is in progress. Wait for it to finish")
	errQuota        = errors.New("OpenSubtitles has reached a quota or rate limit. Try later")
	errAccount      = errors.New("OpenSubtitles denied the download. Check your API key and account token")
	errDownload     = errors.New("Could not complete the download. Check provider quota before trying again")
)

func subtitleAPIKey() string { return strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_API_KEY")) }
func downloadsEnabled() bool {
	return os.Getenv("CASK_OPENSUBTITLES_DOWNLOADS") == "true" && subtitleAPIKey() != ""
}
func validDownload(in contract.SubtitleDownload) bool {
	_, err := hex.DecodeString(in.Selection)
	return len(in.Selection) == 64 && err == nil && subtitleLanguage.MatchString(in.Language) && slices.Contains([]string{"full", "accessible", "forced"}, in.Kind)
}

// Exclude volatile popularity counts. A rematch, relabel or file change invalidates consent.
func subtitleSelection(v *localVideo, lang, kind string, c contract.SubtitleCandidate) string {
	b, _ := json.Marshal([]any{v.track.ID, v.providerID, v.track.Season, v.track.Episode, lang, kind, c.FileID, c.Release, c.URL, c.Accessible, c.Forced})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (s *Service) downloadSubtitle(ctx context.Context, transport http.RoundTripper, v *localVideo, in contract.SubtitleDownload) (contract.PlaybackSubtitle, error) {
	var none contract.PlaybackSubtitle
	if !s.subtitleDownloadMu.TryLock() {
		return none, errDownloadBusy
	}
	defer s.subtitleDownloadMu.Unlock()
	if !searchable(v) || !validDownload(in) {
		return none, errSelection
	}
	video := v.track.ID
	db, err := s.progressStore()
	if err != nil {
		return none, errCaptionStore
	}
	var saved contract.PlaybackSubtitle
	err = db.QueryRowContext(ctx, `SELECT i.id,i.language,i.variant FROM subtitle_downloads d JOIN imported_subtitles i ON i.video=d.video AND i.id=d.track WHERE d.video=? AND d.selection=?`, video, in.Selection).Scan(&saved.ID, &saved.Language, &saved.Variant)
	if err == nil {
		saved.Imported = true
		saved.Format = "vtt"
		return saved, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return none, errCaptionStore
	}

	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	key := strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_API_KEY"))
	results, err := searchSubtitles(ctx, transport, key, v, in.Language, in.Kind)
	if err != nil {
		return none, errDownload
	}
	i := slices.IndexFunc(results.Results, func(c contract.SubtitleCandidate) bool { return c.Selection == in.Selection })
	if i < 0 {
		return none, errSelection
	}
	c := results.Results[i]
	upload := contract.SubtitleUpload{Language: in.Language}
	if c.Forced {
		upload.Variant = "forced"
	} else if c.Accessible {
		upload.Variant = "sdh"
	}
	tracks, err := s.importedTracks(ctx, video)
	if err != nil {
		return none, errCaptionStore
	}
	if len(tracks) >= 16 {
		return none, errCaptionLimit
	}
	for _, t := range tracks {
		if t.Language == in.Language && t.Variant == upload.Variant {
			return none, errCaptionConflict
		}
	}
	upload.Text, err = fetchSubtitle(ctx, transport, key, c.FileID)
	if err != nil {
		return none, err
	}
	// Recheck file identity after the network round trips.
	f, err := v.open(s.library)
	if err != nil {
		return none, errSelection
	}
	f.Close()
	return s.saveSubtitleJob(ctx, video, upload, in.Selection, "", "", subtitleOrigin{video: v, candidate: c})
}

func fetchSubtitle(ctx context.Context, transport http.RoundTripper, key string, file int) (string, error) {
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	payload, _ := json.Marshal(map[string]any{"file_id": file, "sub_format": "srt"})
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.opensubtitles.com/api/v1/download", bytes.NewReader(payload))
	if err != nil {
		return "", errDownload
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Api-Key", key)
	req.Header.Set("User-Agent", "Cask v1.0")
	if token := strings.TrimSpace(os.Getenv("CASK_OPENSUBTITLES_TOKEN")); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", errDownload
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return "", errAccount
	case 406, 429:
		return "", errQuota
	case 200:
	default:
		return "", errDownload
	}
	var result struct{ Link string }
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil || len(raw) > 16384 || json.Unmarshal(raw, &result) != nil {
		return "", errDownload
	}
	u, err := url.Parse(result.Link)
	if err != nil || u.Scheme != "https" || u.User != nil || !slices.Contains([]string{"www.opensubtitles.com", "dl.opensubtitles.com", "dl.opensubtitles.org"}, u.Host) || !strings.HasPrefix(u.Path, "/download/") || path.Clean(u.Path) != u.Path || strings.Contains(u.Path, "\\") {
		return "", errDownload
	}
	// Never forward account credentials to the temporary file endpoint.
	get, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return "", errDownload
	}
	get.Header.Set("User-Agent", "Cask v1.0")
	content, err := client.Do(get)
	if err != nil {
		return "", errDownload
	}
	defer content.Body.Close()
	if content.StatusCode != 200 {
		return "", errDownload
	}
	data, err := io.ReadAll(io.LimitReader(content.Body, maxSubtitle+1))
	if err != nil {
		return "", errDownload
	}
	if len(data) > maxSubtitle {
		return "", errInvalidCues
	}
	return string(data), nil
}
