package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

var errOptionsUnavailable = errors.New("could not read quality profiles and root folders from the selected manager")
var errManagersReadOnly = errors.New("Radarr and Sonarr delegation is disabled by CASK_MANAGERS_READ_ONLY")

func sourceBinding(src SourceConfig) string {
	sum := sha256.Sum256([]byte(src.ID + "\x00" + src.Kind + "\x00" + src.URL))
	return hex.EncodeToString(sum[:])
}
func mediaKind(src SourceConfig) string {
	switch src.Kind {
	case "radarr":
		return "movie"
	case "sonarr":
		return "series"
	default:
		return ""
	}
}
func (s *Service) source(id string) (SourceConfig, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, src := range s.config.Sources {
		if src.ID == id {
			return src, true
		}
	}
	return SourceConfig{}, false
}

// arrJSON never returns an upstream body or URL in an error. It distinguishes
// an HTTP rejection from ambiguity following a POST.
func (s *Service) arrJSON(ctx context.Context, src SourceConfig, method, path string, query url.Values, body any, out any) (int, error) {
	base, err := url.Parse(src.URL)
	if err != nil {
		return 0, errOptionsUnavailable
	}
	target := base.JoinPath("api", "v3", path)
	target.RawQuery = query.Encode()
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return 0, errOptionsUnavailable
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), reader)
	if err != nil {
		return 0, errOptionsUnavailable
	}
	req.Header.Set("X-Api-Key", src.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, errOptionsUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, errOptionsUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxSourceBytes+1))
	if err != nil || len(b) > maxSourceBytes || json.Unmarshal(b, out) != nil {
		return res.StatusCode, errOptionsUnavailable
	}
	return res.StatusCode, nil
}
func (s *Service) options(ctx context.Context, src SourceConfig) (contract.DelegationOptions, error) {
	if s.managersReadOnly {
		return contract.DelegationOptions{}, errManagersReadOnly
	}
	kind := mediaKind(src)
	if kind == "" {
		return contract.DelegationOptions{}, errors.New("only Radarr and Sonarr support delegation")
	}
	result := contract.DelegationOptions{SourceID: src.ID, SourceName: src.Name, Kind: kind, Binding: sourceBinding(src)}
	// Both reads are independent; cap total latency to the upstream timeout.
	var wg sync.WaitGroup
	var e1, e2 error
	wg.Go(func() {
		_, e1 = s.arrJSON(ctx, src, http.MethodGet, "qualityprofile", nil, nil, &result.QualityProfiles)
	})
	// Arr uses camelCase for freeSpace; map only the fields we expose.
	var roots []struct {
		ID         int    `json:"id"`
		Path       string `json:"path"`
		FreeSpace  *int64 `json:"freeSpace"`
		Accessible *bool  `json:"accessible"`
	}
	wg.Go(func() { _, e2 = s.arrJSON(ctx, src, http.MethodGet, "rootfolder", nil, nil, &roots) })
	wg.Wait()
	result.RootFolders = []contract.RootFolder{}
	for _, r := range roots {
		if r.ID <= 0 || strings.TrimSpace(r.Path) == "" || len(r.Path) > 2048 || strings.ContainsAny(r.Path, "\x00\r\n") {
			return contract.DelegationOptions{}, errOptionsUnavailable
		}
		if r.Accessible != nil && !*r.Accessible {
			continue
		}
		result.RootFolders = append(result.RootFolders, contract.RootFolder{ID: r.ID, Path: r.Path, FreeSpace: r.FreeSpace})
	}
	if e1 != nil || e2 != nil || result.QualityProfiles == nil || roots == nil || len(roots) > 1000 || len(result.QualityProfiles) > 1000 {
		return contract.DelegationOptions{}, errOptionsUnavailable
	}
	profileIDs := map[int]bool{}
	for _, p := range result.QualityProfiles {
		if p.ID <= 0 || p.Name == "" || len(p.Name) > 512 || profileIDs[p.ID] {
			return contract.DelegationOptions{}, errOptionsUnavailable
		}
		profileIDs[p.ID] = true
	}
	rootIDs := map[int]bool{}
	for _, r := range result.RootFolders {
		if rootIDs[r.ID] {
			return contract.DelegationOptions{}, errOptionsUnavailable
		}
		rootIDs[r.ID] = true
	}
	return result, nil
}
func validTarget(o contract.DelegationOptions, t contract.DelegationTarget) bool {
	if o.SourceID != t.SourceID || o.Binding != t.Binding {
		return false
	}
	profile, root := false, false
	for _, p := range o.QualityProfiles {
		if p.ID == t.QualityProfileID {
			profile = true
		}
	}
	for _, r := range o.RootFolders {
		if r.ID == t.RootFolderID && r.Path == t.RootFolderPath {
			root = true
		}
	}
	return profile && root
}
func result(status, message string) contract.DelegationResult {
	return contract.DelegationResult{Status: status, Message: message}
}
func matchIdentity(kind string, tmdb, tvdb int, item contract.Item) bool {
	return item.Kind == kind && ((kind == "movie" && item.TMDBID == tmdb) ||
		(kind == "series" && item.TVDBID == tvdb && (item.TMDBID == 0 || item.TMDBID == tmdb)))
}

// delegate serializes Cask's external mutation with connection edits. It
// performs only a create (never modifies/deletes a remote record), after
// checking every configured same-kind manager for conflicting identity.
func (s *Service) delegate(ctx context.Context, in contract.DelegationInput) contract.DelegationResult {
	// Existing routes and queued jobs can predate the operator setting.
	// Reconciliation only reads inventory and returns before creation.
	if s.managersReadOnly && !in.ReconcileOnly {
		return result("blocked", errManagersReadOnly.Error())
	}
	s.delegationMu.Lock()
	defer s.delegationMu.Unlock()
	if ctx.Err() != nil {
		return result("retryable", "Delegation request expired before execution")
	}
	if in.TMDBID <= 0 || (in.Kind != "movie" && in.Kind != "series") {
		return result("blocked", "Invalid media identity")
	}
	if in.Kind == "series" && in.TVDBID <= 0 {
		return result("blocked", "The metadata provider did not supply an exact TVDB ID")
	}
	target, ok := s.source(in.Target.SourceID)
	if !ok || mediaKind(target) != in.Kind || sourceBinding(target) != in.Target.Binding {
		return result("blocked", "The saved manager connection has changed; review the route")
	}
	s.mu.Lock()
	sources := append([]SourceConfig(nil), s.config.Sources...)
	s.mu.Unlock()
	// The cached inventory is deliberately NOT used before writes. A source
	// unavailable during conflict detection must not be mistaken for absence.
	type inspection struct {
		items []contract.Item
		err   error
	}
	checks := make([]inspection, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		if mediaKind(src) != in.Kind {
			continue
		}
		wg.Go(func() { checks[i].items, checks[i].err = arrInventory(ctx, s.client, src) })
	}
	wg.Wait()
	found, unknown := 0, false
	for i, src := range sources {
		if mediaKind(src) != in.Kind {
			continue
		}
		if checks[i].err != nil {
			unknown = true
			continue
		}
		for _, item := range checks[i].items {
			if matchIdentity(in.Kind, in.TMDBID, in.TVDBID, item) {
				found++
			} else if in.Kind == "series" && (item.TMDBID == in.TMDBID || item.TVDBID == in.TVDBID) {
				return result("blocked", "A Sonarr series shares a provider ID but the other ID is missing or conflicting. Review the series before delegating.")
			}
		}
	}
	if found > 1 {
		return result("blocked", "Multiple configured managers contain this title; no changes were made")
	}
	if found == 1 {
		return result("already_managed", "An exact matching title exists in a connected manager; no changes were made")
	}
	if unknown {
		return result("retryable", "A configured manager is unavailable; conflict checks must succeed before adding")
	}
	if s.library != "" {
		source, items := localScan(ctx, s.library)
		if source.Status != "connected" {
			return result("retryable", "Could not verify the local library")
		}
		for _, item := range items {
			if item.Kind == in.Kind && item.TMDBID > 0 && item.TMDBID == in.TMDBID {
				return result("blocked", "A matching local title exists. Review it before delegating.")
			}
		}
	}
	if in.ReconcileOnly {
		return result("not_found", "No matching managed title was found; verify the manager before any new attempt")
	}
	opts, err := s.options(ctx, target)
	if err != nil {
		return result("retryable", "Could not refresh manager profiles and root folders")
	}
	if !validTarget(opts, in.Target) {
		return result("blocked", "The route profile or root folder has changed; review the route")
	}
	// Take an exact identity lookup from the selected manager, then construct
	// an allowlisted resource. Never forward arbitrary lookup properties such
	// as an existing id, path, tags, addOptions, or remote controls.
	payload, lookupStatus := s.lookupPayload(ctx, target, in)
	if payload == nil {
		return lookupStatus
	}
	resource := "movie"
	if in.Kind == "series" {
		resource = "series"
	}
	var created arrRecord
	code, err := s.arrJSON(ctx, target, http.MethodPost, resource, nil, payload, &created)
	if err != nil {
		// Even a conflict or validation response may race a preceding
		// upstream operation. Discovery reconciles by identity before any
		// further write. Transport failures are never blindly retried.
		if code == 401 || code == 403 {
			return result("blocked", "The manager rejected credentials for adding a title")
		}
		return result("uncertain", "The manager did not confirm creation; checking for an exact match")
	}
	item := contract.Item{Kind: in.Kind, TMDBID: created.TMDBID, TVDBID: created.TVDBID}
	if created.ID <= 0 || !matchIdentity(in.Kind, in.TMDBID, in.TVDBID, item) {
		return result("uncertain", "The manager returned an unconfirmed identity; checking for an exact match")
	}
	s.mu.Lock()
	s.generation++
	s.cache = snapshot{}
	s.mu.Unlock()
	return result("delegated", "Added to the selected manager")
}

type arrLookup struct {
	Title      string          `json:"title"`
	TitleSlug  string          `json:"titleSlug"`
	Year       int             `json:"year"`
	TMDBID     int             `json:"tmdbId"`
	TVDBID     int             `json:"tvdbId"`
	IMDbID     string          `json:"imdbId"`
	SeriesType string          `json:"seriesType"`
	Images     json.RawMessage `json:"images"`
	Seasons    []struct {
		SeasonNumber int `json:"seasonNumber"`
	} `json:"seasons"`
}

func (s *Service) lookupPayload(ctx context.Context, src SourceConfig, in contract.DelegationInput) (map[string]any, contract.DelegationResult) {
	var entry arrLookup
	if in.Kind == "movie" {
		code, err := s.arrJSON(ctx, src, http.MethodGet, "movie/lookup/tmdb", url.Values{"tmdbId": {strconv.Itoa(in.TMDBID)}}, nil, &entry)
		if err != nil {
			if code == 404 {
				return nil, result("blocked", "Radarr could not resolve this TMDB ID")
			}
			return nil, result("retryable", "Radarr lookup is unavailable")
		}
		if entry.TMDBID != in.TMDBID {
			return nil, result("blocked", "Radarr lookup returned a different identity")
		}
	} else {
		var items []arrLookup
		_, err := s.arrJSON(ctx, src, http.MethodGet, "series/lookup", url.Values{"term": {"tvdb:" + strconv.Itoa(in.TVDBID)}}, nil, &items)
		if err != nil {
			return nil, result("retryable", "Sonarr lookup is unavailable")
		}
		count := 0
		for _, i := range items {
			if i.TVDBID == in.TVDBID {
				count++
				entry = i
			}
		}
		if count != 1 || (entry.TMDBID > 0 && entry.TMDBID != in.TMDBID) {
			return nil, result("blocked", "Sonarr could not resolve a unique compatible TVDB ID")
		}
	}
	if strings.TrimSpace(entry.Title) == "" || len(entry.Title) > 1024 || entry.TitleSlug == "" || len(entry.TitleSlug) > 512 {
		return nil, result("blocked", "Manager lookup did not return valid title metadata")
	}
	payload := map[string]any{"title": entry.Title, "titleSlug": entry.TitleSlug, "year": entry.Year, "qualityProfileId": in.Target.QualityProfileID, "rootFolderPath": in.Target.RootFolderPath, "monitored": true}
	if entry.IMDbID != "" {
		payload["imdbId"] = entry.IMDbID
	}
	if len(entry.Images) > 0 && len(entry.Images) <= 64<<10 {
		payload["images"] = entry.Images
	}
	if in.Kind == "movie" {
		payload["tmdbId"] = in.TMDBID
		payload["minimumAvailability"] = "released"
		payload["addOptions"] = map[string]bool{"searchForMovie": in.Target.SearchOnAdd}
	} else {
		if entry.SeriesType != "standard" && entry.SeriesType != "daily" && entry.SeriesType != "anime" {
			return nil, result("blocked", "Sonarr lookup returned an unsupported series type")
		}
		if len(entry.Seasons) == 0 || len(entry.Seasons) > 1000 {
			return nil, result("blocked", "Sonarr lookup did not return valid seasons")
		}
		seasons := make([]map[string]any, 0, len(entry.Seasons))
		seen := map[int]bool{}
		for _, v := range entry.Seasons {
			if v.SeasonNumber < 0 || seen[v.SeasonNumber] {
				return nil, result("blocked", "Sonarr lookup returned invalid seasons")
			}
			seen[v.SeasonNumber] = true
			seasons = append(seasons, map[string]any{"seasonNumber": v.SeasonNumber, "monitored": v.SeasonNumber > 0})
		}
		payload["tvdbId"] = in.TVDBID
		payload["seriesType"] = entry.SeriesType
		payload["seasonFolder"] = true
		payload["seasons"] = seasons
		payload["addOptions"] = map[string]any{"monitor": "all", "searchForMissingEpisodes": in.Target.SearchOnAdd, "searchForCutoffUnmetEpisodes": false}
	}
	return payload, contract.DelegationResult{}
}
func (s *Service) registerDelegation(mux *http.ServeMux, token string) {
	mux.Handle("GET /v1/delegation-options/{id}", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		src, ok := s.source(r.PathValue("id"))
		if !ok {
			connectionResponse(w, nil, errNotFound)
			return
		}
		v, err := s.options(r.Context(), src)
		connectionResponse(w, v, err)
	})))
	mux.Handle("PUT /v1/delegation", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		var in contract.DelegationInput
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
			connectionResponse(w, nil, errors.New("invalid delegation input"))
			return
		}
		connectionResponse(w, s.delegate(ctx, in), nil)
	})))
}
