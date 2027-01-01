package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/pkg/requestid"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type subtitleInventoryInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Offset        int    `query:"offset" minimum:"0" default:"0"`
}
type subtitleSearchInput struct {
	PlaybackFileInput
	Language string `query:"language" required:"true" pattern:"^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$"`
	Kind     string `query:"kind" required:"true" enum:"full,forced,accessible"`
}
type playbackTitleInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Key           string `path:"key" pattern:"^([a-f0-9]{64}|(movie|series)-[1-9][0-9]{0,9})$" doc:"Local item ID without cask:library: or movie-/series- followed by a TMDB ID."`
}
type PlaybackFileInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" pattern:"^[0-9a-f]{64}$"`
}
type playerPreferenceInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
}
type playerPreferenceWrite struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.PlayerPreferences
}
type playbackProgressInput struct {
	PlaybackFileInput
	Body contract.PlaybackWrite
}
type subtitleDownloadInput struct {
	PlaybackFileInput
	Body contract.SubtitleDownload
}
type SubtitleJobInput struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	ID            string `path:"id" format:"uuid" doc:"Client-generated UUIDv7. Reuse when retrying the same plan."`
}
type subtitleAutomationWrite struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
	Body          contract.SubtitleAutomationConfig
}

type subtitleJobWrite struct {
	SubtitleJobInput
	Body contract.SubtitlePlan
}
type subtitleJobList struct {
	Authorization string `header:"Authorization" required:"false" hidden:"true"`
}
type subtitleImportInput struct {
	PlaybackFileInput
	Body contract.SubtitleUpload
}
type subtitleDeleteInput struct {
	PlaybackFileInput
	Track string `path:"track" pattern:"^[0-9a-f]{64}$"`
}
type playbackSubtitleInput struct {
	PlaybackFileInput
	Track  string `path:"track" pattern:"^[0-9a-f]{64}$"`
	Cookie string `header:"Cookie" required:"false" hidden:"true"`
	Site   string `header:"Sec-Fetch-Site" required:"false" hidden:"true"`
}
type playbackStreamInput struct {
	AudioTrack string `query:"audio_track" required:"false" pattern:"^([1-9]|[12][0-9]|3[0-2])$" doc:"One-based audio track from the format response. Requires segment."`
	Quality    string `query:"quality" required:"false" enum:"720p,480p,360p" doc:"Server conversion ceiling. Requires segment. Defaults to 720p."`
	PlaybackFileInput
	Segment string `query:"segment" required:"false" pattern:"^(0|[1-9][0-9]{0,5})$" doc:"Zero-based compatibility segment. Returns a self-initializing fragmented MP4 when the format reports segment_seconds. Byte ranges apply to the original stream only."`
	Cookie  string `header:"Cookie" required:"false" hidden:"true"`
	Site    string `header:"Sec-Fetch-Site" required:"false" hidden:"true"`
	Range   string `header:"Range" maxLength:"128" doc:"Single byte range for seeking."`
	IfRange string `header:"If-Range" maxLength:"256"`
}

func (cfg Config) canPlay(p auth.Principal) bool {
	return cfg.isAdmin(p) || cfg.canView(p) && canViewCatalog(p.Subject, cfg.PlaybackViewers)
}

// Native video elements cannot attach Authorization to range requests.
// Exchange only the session cookie with the trusted Better Auth service,
// verify the same signed claims as the JSON API, and never put tokens in URLs.
func browserAuthorization(ctx context.Context, client *http.Client, webURL, rawCookie string) string {
	if rawCookie == "" || webURL == "" {
		return ""
	}
	web, err := validURL(webURL, "web URL")
	if err != nil {
		return ""
	}
	req, err := http.NewRequestWithContext(ctx, "GET", web.JoinPath("api", "auth", "token").String(), nil)
	if err != nil {
		return ""
	}
	cookies, err := http.ParseCookie(rawCookie)
	if err != nil {
		return ""
	}
	for _, c := range cookies {
		if c.Name == "better-auth.session_token" || c.Name == "__Secure-better-auth.session_token" {
			req.AddCookie(c)
		}
	}
	if req.Header.Get("Cookie") == "" {
		return ""
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	var out struct {
		Token string `json:"token"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(&out) != nil || out.Token == "" {
		return ""
	}
	return "Bearer " + out.Token
}

func registerPlayback(api huma.API, cfg Config, base, acquisitionBase, discoveryBase *url.URL, verifier *auth.Verifier, client *http.Client) {
	target := base.JoinPath("v1", "playback")
	authorize := func(ctx context.Context, bearer string) (http.Header, error) {
		p, err := verifier.Verify(ctx, bearer)
		if err != nil {
			return nil, huma.Error401Unauthorized("Sign in to play local media")
		}
		if !cfg.canPlay(p) {
			return nil, huma.Error403Forbidden("Local playback access required")
		}
		if cfg.InternalToken == "" {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		h := http.Header{}
		h.Set("X-Cask-Subject", p.Subject)
		if cfg.isAdmin(p) {
			h.Set("X-Cask-Admin", "true")
		}
		return h, nil
	}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/v1/playback/" + path, Summary: summary, Tags: []string{"Playback"}, Security: []map[string][]string{{"bearerAuth": {}}}, Errors: []int{400, 401, 403, 404, 409, 422, 503}, MaxBodyBytes: 2048}
	}
	huma.Register(api, op("playback-list", "GET", "titles/{key}", "List local videos in episode order with your saved positions"), func(ctx context.Context, i *playbackTitleInput) (*connectionOutput[contract.PlaybackList], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackList](ctx, client, cfg, target.JoinPath("titles", i.Key), "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("file-players", "GET", "files/{id}/players", "Check external player choices for a local video"), func(ctx context.Context, i *PlaybackFileInput) (*connectionOutput[contract.FilePlayers], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.FilePlayers](ctx, client, cfg, target.JoinPath("files", i.ID, "players"), "GET", nil, h, "Catalog")
	})
	prefs := target.JoinPath("player-preferences")
	huma.Register(api, op("player-preferences", "GET", "player-preferences", "Get your preferred and fallback players"), func(ctx context.Context, i *playerPreferenceInput) (*connectionOutput[contract.PlayerPreferences], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlayerPreferences](ctx, client, cfg, prefs, "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("save-player-preferences", "PUT", "player-preferences", "Choose your preferred and fallback players"), func(ctx context.Context, i *playerPreferenceWrite) (*connectionOutput[contract.PlayerPreferences], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlayerPreferences](ctx, client, cfg, prefs, "PUT", i.Body, h, "Catalog")
	})
	huma.Register(api, op("playback-format", "GET", "files/{id}/format", "Inspect local media codecs for browser playback"), func(ctx context.Context, i *PlaybackFileInput) (*connectionOutput[contract.PlaybackFormat], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackFormat](ctx, client, cfg, target.JoinPath("files", i.ID, "format"), "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("save-playback-progress", "PUT", "files/{id}/progress", "Save your position or mark a local video finished"), func(ctx context.Context, i *playbackProgressInput) (*connectionOutput[contract.PlaybackProgress], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackProgress](ctx, client, cfg, target.JoinPath("files", i.ID, "progress"), "PUT", i.Body, h, "Catalog")
	})
	huma.Register(api, op("playback-analytics", "GET", "analytics", "Review aggregate Cask playback over thirty UTC days"), func(ctx context.Context, i *IdentityInput) (*connectionOutput[contract.ViewingReport], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		if h.Get("X-Cask-Admin") != "true" {
			return nil, huma.Error403Forbidden("Administrator access required")
		}
		return requestService[contract.ViewingReport](ctx, client, cfg, target.JoinPath("analytics"), "GET", nil, h, "Catalog")
	})
	subtitleAdmin := func(ctx context.Context, bearer string) (http.Header, error) {
		h, err := authorize(ctx, bearer)
		if err != nil {
			return nil, err
		}
		if h.Get("X-Cask-Admin") != "true" {
			return nil, huma.Error403Forbidden("Administrator access required to manage subtitles")
		}
		return h, nil
	}
	automation := target.JoinPath("subtitle-automation")
	huma.Register(api, op("get-subtitle-automation", "GET", "subtitle-automation", "Review library subtitle automation, daily usage and recent results"), func(ctx context.Context, i *subtitleJobList) (*connectionOutput[contract.SubtitleAutomation], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleAutomation](ctx, client, cfg, automation, "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("set-subtitle-automation", "PUT", "subtitle-automation", "Configure recurring exact subtitle downloads for local movies and episodes"), func(ctx context.Context, i *subtitleAutomationWrite) (*connectionOutput[contract.SubtitleAutomation], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleAutomation](ctx, client, cfg, automation, "PUT", i.Body, h, "Catalog")
	})
	jobs := target.JoinPath("subtitle-jobs")
	huma.Register(api, op("list-subtitle-jobs", "GET", "subtitle-jobs", "Review scheduled subtitle checks and recent results"), func(ctx context.Context, i *subtitleJobList) (*connectionOutput[contract.SubtitleJobs], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleJobs](ctx, client, cfg, jobs, "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("schedule-subtitle-job", "PUT", "subtitle-jobs/{id}", "Check daily for seven days and allow one exact subtitle download"), func(ctx context.Context, i *subtitleJobWrite) (*connectionOutput[contract.SubtitleJob], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleJob](ctx, client, cfg, jobs.JoinPath(i.ID), "PUT", i.Body, h, "Catalog")
	})
	huma.Register(api, op("cancel-subtitle-job", "DELETE", "subtitle-jobs/{id}", "Stop future subtitle checks without removing imported tracks"), func(ctx context.Context, i *SubtitleJobInput) (*connectionOutput[contract.SubtitleJob], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleJob](ctx, client, cfg, jobs.JoinPath(i.ID), "DELETE", nil, h, "Catalog")
	})
	huma.Register(api, op("subtitle-inventory", "GET", "subtitle-inventory", "List local videos for subtitle checks, up to 100 per page"), func(ctx context.Context, i *subtitleInventoryInput) (*connectionOutput[contract.SubtitleInventory], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		u := target.JoinPath("subtitle-inventory")
		u.RawQuery = "offset=" + strconv.Itoa(i.Offset)
		return requestService[contract.SubtitleInventory](ctx, client, cfg, u, "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("subtitle-search", "GET", "files/{id}/subtitle-search", "Search OpenSubtitles by linked TMDB ID and language"), func(ctx context.Context, i *subtitleSearchInput) (*connectionOutput[contract.SubtitleSearch], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		u := target.JoinPath("files", i.ID, "subtitle-search")
		u.RawQuery = url.Values{"language": {i.Language}, "kind": {i.Kind}}.Encode()
		return requestService[contract.SubtitleSearch](ctx, client, cfg, u, "GET", nil, h, "Catalog")
	})
	download := op("download-subtitle", "POST", "files/{id}/subtitle-download", "Download and import a reviewed OpenSubtitles release using provider quota")
	download.DefaultStatus = 200
	huma.Register(api, download, func(ctx context.Context, i *subtitleDownloadInput) (*connectionOutput[contract.PlaybackSubtitle], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackSubtitle](ctx, client, cfg, target.JoinPath("files", i.ID, "subtitle-download"), "POST", i.Body, h, "Catalog")
	})
	upload := op("import-subtitle", "POST", "files/{id}/subtitles", "Import shared text subtitles for a local video without changing media files")
	upload.MaxBodyBytes = 4 << 20
	upload.DefaultStatus = 200
	huma.Register(api, upload, func(ctx context.Context, i *subtitleImportInput) (*connectionOutput[contract.PlaybackSubtitle], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackSubtitle](ctx, client, cfg, target.JoinPath("files", i.ID, "subtitles"), "POST", i.Body, h, "Catalog")
	})
	huma.Register(api, op("remove-subtitle", "DELETE", "files/{id}/subtitles/{track}", "Remove only a Cask-imported subtitle from a local video"), func(ctx context.Context, i *subtitleDeleteInput) (*connectionOutput[contract.SubtitleRemoval], error) {
		h, err := subtitleAdmin(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		return requestService[contract.SubtitleRemoval](ctx, client, cfg, target.JoinPath("files", i.ID, "subtitles", i.Track), "DELETE", nil, h, "Catalog")
	})
	// Bound the response header wait but allow an entire feature to stream.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 25 * time.Second
	transport.DisableCompression = true
	stream := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session := &http.Client{Timeout: 5 * time.Second, CheckRedirect: stream.CheckRedirect}
	mediaAccess := func(ctx context.Context, bearer, site, cookie string) (http.Header, error) {
		if bearer == "" {
			if site != "" && site != "same-origin" && site != "none" {
				return nil, huma.Error403Forbidden("Open this video in Cask")
			}
			bearer = browserAuthorization(ctx, session, cfg.WebURL, cookie)
		}
		return authorize(ctx, bearer)
	}
	sub := op("playback-subtitle", "GET", "files/{id}/subtitles/{track}", "Read a local subtitle track as plain WebVTT cues")
	sub.Security = append(sub.Security, map[string][]string{"browserSession": {}})
	sub.Responses = map[string]*huma.Response{"200": {Description: "Subtitle cues", Content: map[string]*huma.MediaType{"text/vtt": {Schema: &huma.Schema{Type: "string"}}}}}
	huma.Register(api, sub, func(ctx context.Context, i *playbackSubtitleInput) (*huma.StreamResponse, error) {
		h, err := mediaAccess(ctx, i.Authorization, i.Site, i.Cookie)
		if err != nil {
			return nil, err
		}
		out, err := requestService[contract.SubtitleFile](ctx, client, cfg, target.JoinPath("files", i.ID, "subtitles", i.Track), "GET", nil, h, "Catalog")
		if err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(c huma.Context) {
			c.SetHeader("Cache-Control", "private, no-store")
			c.SetHeader("Cross-Origin-Resource-Policy", "same-origin")
			c.SetHeader("X-Content-Type-Options", "nosniff")
			c.SetHeader("Content-Type", "text/vtt; charset=utf-8")
			c.SetStatus(200)
			_, _ = c.BodyWriter().Write([]byte(out.Body.VTT))
		}}, nil
	})
	checkTransfer := func(ctx context.Context, h http.Header, id string) error {
		h.Set("X-Cask-Catalog-Access", "true")
		result, err := requestService[bool](ctx, client, cfg, discoveryBase.JoinPath("v1", "streams", "authorize", id), "GET", nil, h, "Discovery")
		if err != nil {
			return err
		}
		if !result.Body {
			return huma.Error403Forbidden("Stream approval required")
		}
		return nil
	}
	proxy := func(ctx context.Context, method string, urlTarget *url.URL, i *playbackStreamInput, transfer bool) (*huma.StreamResponse, error) {
		h, err := mediaAccess(ctx, i.Authorization, i.Site, i.Cookie)
		if err != nil {
			return nil, err
		}
		if transfer {
			if err := checkTransfer(ctx, h, i.ID); err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, urlTarget.String(), nil)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Catalog unavailable")
		}
		if i.Segment != "" {
			q := url.Values{"segment": {i.Segment}}
			if i.AudioTrack != "" {
				q.Set("audio_track", i.AudioTrack)
			}
			if i.Quality != "" {
				q.Set("quality", i.Quality)
			}
			req.URL.RawQuery = q.Encode()
		} else if i.AudioTrack != "" || i.Quality != "" {
			return nil, huma.Error400BadRequest("Audio and quality selection require server conversion")
		}
		req.Header = h
		req.Header.Set("Authorization", "Bearer "+cfg.InternalToken)
		if i.Range != "" {
			req.Header.Set("Range", i.Range)
		}
		if i.IfRange != "" {
			req.Header.Set("If-Range", i.IfRange)
		}
		requestid.Propagate(req)
		res, err := stream.Do(req)
		if err != nil {
			return nil, huma.Error503ServiceUnavailable("Cannot open local video")
		}
		return &huma.StreamResponse{Body: func(c huma.Context) {
			defer res.Body.Close()
			c.SetHeader("Cache-Control", "private, no-store")
			c.SetHeader("Cross-Origin-Resource-Policy", "same-origin")
			c.SetHeader("X-Content-Type-Options", "nosniff")
			if v := res.Header.Get("Content-Range"); v != "" {
				c.SetHeader("Content-Range", v)
			}
			if res.StatusCode != 200 && res.StatusCode != 206 {
				switch res.StatusCode {
				case 404, 409, 415, 416:
					c.SetStatus(res.StatusCode)
				default:
					c.SetStatus(503)
				}
				return
			}
			for _, k := range []string{"Content-Length", "Content-Type", "ETag", "Accept-Ranges", "Last-Modified"} {
				if v := res.Header.Get(k); v != "" {
					c.SetHeader(k, v)
				}
			}
			c.SetStatus(res.StatusCode)
			if method != "HEAD" {
				_, _ = io.Copy(c.BodyWriter(), res.Body)
			}
		}}, nil
	}
	previews := acquisitionBase.JoinPath("v1", "playback", "transfers")
	verifiedTransfer := func(ctx context.Context, i PlaybackFileInput) (http.Header, error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		if err := checkTransfer(ctx, h, i.ID); err != nil {
			return nil, err
		}
		status, err := requestService[acquisition.TransferBuffer](ctx, client, cfg, previews.JoinPath(i.ID), "GET", nil, h, "Acquisition")
		if err != nil {
			return nil, err
		}
		if status.Body.Required < 1 || status.Body.Verified != status.Body.Required {
			return nil, huma.Error409Conflict("Transfer is still buffering")
		}
		h.Set("X-Cask-Verified-Transfer", i.ID)
		return h, nil
	}
	huma.Register(api, op("transfer-format", "GET", "transfers/{id}/format", "Check server conversion for a verified Matroska transfer"), func(ctx context.Context, i *PlaybackFileInput) (*connectionOutput[contract.PlaybackFormat], error) {
		h, err := verifiedTransfer(ctx, *i)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackFormat](ctx, client, cfg, target.JoinPath("transfers", i.ID, "format"), "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("transfer-progress", "GET", "transfers/{id}/progress", "Read your position in a verified transfer"), func(ctx context.Context, i *PlaybackFileInput) (*connectionOutput[contract.TransferPosition], error) {
		h, err := verifiedTransfer(ctx, *i)
		if err != nil {
			return nil, err
		}
		return requestService[contract.TransferPosition](ctx, client, cfg, target.JoinPath("transfers", i.ID, "progress"), "GET", nil, h, "Catalog")
	})
	huma.Register(api, op("save-transfer-progress", "PUT", "transfers/{id}/progress", "Save your transfer position across library import"), func(ctx context.Context, i *playbackProgressInput) (*connectionOutput[contract.PlaybackProgress], error) {
		h, err := verifiedTransfer(ctx, i.PlaybackFileInput)
		if err != nil {
			return nil, err
		}
		return requestService[contract.PlaybackProgress](ctx, client, cfg, target.JoinPath("transfers", i.ID, "progress"), "PUT", i.Body, h, "Catalog")
	})
	huma.Register(api, op("playback-buffer", "GET", "transfers/{id}", "Check the verified opening and index pieces of a confirmed Cask transfer"), func(ctx context.Context, i *PlaybackFileInput) (*connectionOutput[acquisition.TransferBuffer], error) {
		h, err := authorize(ctx, i.Authorization)
		if err != nil {
			return nil, err
		}
		if err := checkTransfer(ctx, h, i.ID); err != nil {
			return nil, err
		}
		return requestService[acquisition.TransferBuffer](ctx, client, cfg, previews.JoinPath(i.ID), "GET", nil, h, "Acquisition")
	})
	for _, method := range []string{"GET", "HEAD"} {
		o := op("playback-stream-"+strings.ToLower(method), method, "files/{id}/stream", "Read local video using an access token or same-origin Better Auth session")
		o.Security = append(o.Security, map[string][]string{"browserSession": {}})
		o.Responses = map[string]*huma.Response{
			"200": {Description: "Video", Content: map[string]*huma.MediaType{"video/*": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}},
			"206": {Description: "Requested range of video bytes", Content: map[string]*huma.MediaType{"video/*": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}},
			"415": {Description: "No video stream"}, "416": {Description: "Unsatisfiable or multiple ranges"},
		}
		huma.Register(api, o, func(ctx context.Context, i *playbackStreamInput) (*huma.StreamResponse, error) {
			return proxy(ctx, method, target.JoinPath("files", i.ID, "stream"), i, false)
		})
		if method == "GET" {
			preview := op("playback-transfer-stream", "GET", "transfers/{id}/stream", "Preview verified bytes while downloading a confirmed transfer")
			preview.Responses = o.Responses
			preview.Security = o.Security
			huma.Register(api, preview, func(ctx context.Context, i *playbackStreamInput) (*huma.StreamResponse, error) {
				if i.Segment != "" {
					return proxy(ctx, method, target.JoinPath("transfers", i.ID, "stream"), i, true)
				}
				return proxy(ctx, method, previews.JoinPath(i.ID, "stream"), i, true)
			})
		}
	}
}
