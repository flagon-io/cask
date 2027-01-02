package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

const maxConnections = 12
const maxStateBytes = 128 << 10
const sourceTimeout = 12 * time.Second

type serviceError struct {
	status  int
	message string
}

func (e serviceError) Error() string        { return e.message }
func fail(status int, message string) error { return serviceError{status, message} }

var sourceTag = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

type savedConnection struct {
	// Tag edits change the HTTP revision but leave automation and RSS pinned.
	BindingRevision int    `json:"binding_revision,omitempty"`
	BudgetHour      int64  `json:"budget_hour,omitempty"`
	Instance        string `json:"instance,omitempty"`
	contract.AcquisitionConnection
	Secret    string `json:"secret,omitempty"`
	RSSCookie string `json:"rss_cookie,omitempty"`
}
type state struct {
	Seeding     contract.SeedingSettings `json:"seeding,omitzero"`
	Connections []savedConnection        `json:"connections"`
}
type Service struct {
	streams         map[string]streamAccess // protected by writeMu
	clientsReadOnly bool
	catalogTarget   *url.URL
	cross           *crossSeeds
	rssMu           sync.Mutex
	rssHistory      map[string]rssSnapshot
	healthMu        sync.Mutex
	healthSaved     time.Time
	health          map[string]contract.SourceHealth
	writeMu         sync.Mutex
	receipts        []dispatchReceipt // protected by writeMu
	mu              sync.Mutex
	path            string
	state           state
	registry        *adapter.Registry
	// Serialize queue refreshes so polling clients cannot multiply legacy login attempts.
	queueMu         sync.Mutex
	history         []savedChange
	historyDirty    bool
	queueCache      contract.AcquisitionTransferOverview
	queueAt         time.Time
	budgetClock     func() time.Time
	generation      uint64
	queueGeneration uint64
}

func Open(path string) (*Service, error) {
	return OpenWithAdapters(path, adapter.Builtins()...)
}

func OpenWithAdapters(path string, drivers ...adapter.Adapter) (*Service, error) {
	registry, err := adapter.NewRegistry(drivers...)
	if err != nil {
		return nil, err
	}
	s := &Service{health: make(map[string]contract.SourceHealth), path: path, state: state{Connections: []savedConnection{}}, registry: registry}
	// Apply before loading saved clients. A previously writable connection
	// or an in-flight approval cannot override the operator at runtime.
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CASK_CLIENTS_READ_ONLY"))) {
	case "", "false":
	case "true":
		s.clientsReadOnly = true
	default:
		return nil, errors.New("CASK_CLIENTS_READ_ONLY must be true or false")
	}
	if path == "" {
		return s, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, errors.New("cannot read acquisition configuration")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if err != nil || len(b) > maxStateBytes || json.Unmarshal(b, &s.state) != nil || len(s.state.Connections) > maxConnections || !validSeeding(s.state.Seeding) {
		return nil, errors.New("invalid acquisition configuration")
	}
	seen := map[string]bool{}
	for _, c := range s.state.Connections {
		if !ident.ValidV7(c.ID) || c.Revision < 1 || seen[c.ID] || s.validate(c) != nil || c.HasSecret != (c.Secret != "" || c.RSSCookie != "") {
			return nil, errors.New("invalid acquisition connection")
		}
		seen[c.ID] = true
	}
	s.loadHealth()
	s.loadTransferHistory()
	if err := s.loadReceipts(); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Service) Adapters() contract.AcquisitionAdapters {
	out := s.registry.List()
	out.ManagedVPN = os.Getenv("CASK_VPN_MANAGED") != ""
	out.SourceProxy = os.Getenv("CASK_SOURCE_PROXY") != "" && !out.ManagedVPN
	return out
}
func (c savedConnection) driverConnection() adapter.Connection {
	return adapter.Connection{RSSCookie: c.RSSCookie, InspectPrivateEnclosures: c.InspectPrivateEnclosures, ArchiveLimitGiB: c.ArchiveLimitGiB, ProtectSeeding: c.ProtectSeeding, PrivateTrackerOrigin: c.PrivateTrackerOrigin, AllowSubmissions: c.AllowSubmissions, FlareSolverrURL: c.FlareSolverrURL, ID: c.ID, Revision: c.Revision, URL: c.URL, Username: c.Username, Secret: c.Secret}
}
func (s *Service) validate(c savedConnection) error {
	driver, definition, ok := s.registry.Get(c.Kind)
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 100 || strings.ContainsAny(c.Name, "\x00\r\n") || !ok {
		return fail(400, "Invalid connection name or kind")
	}
	u, err := url.Parse(c.URL)
	if err != nil || u == nil || len(c.URL) > 2048 || !slices.Contains(definition.EndpointSchemes, u.Scheme) || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.ContainsAny(c.URL, "\x00\r\n") {
		return fail(400, "Use a complete supported endpoint without credentials, query or fragment")
	}
	if c.DownloadFolders != (contract.DownloadFolders{}) && !slices.Contains(definition.Capabilities, "download_folders") {
		return fail(400, "This client cannot set a folder for new downloads")
	}
	if !contract.ValidDownloadFolders(c.DownloadFolders, c.RemoteDownloadRoot) {
		return fail(400, "Set the client folder first and use relative movie and TV folders without dot segments or trailing slashes")
	}
	if !contract.ValidDownloadMapping(c.DownloadMapping) {
		return fail(400, "Use an absolute client directory and a relative downloads subfolder without dot segments or trailing slashes")
	}
	if c.RemoteDownloadRoot != "" && !slices.Contains(definition.Capabilities, "download_mapping") {
		return fail(400, "This connection does not support completed downloads")
	}
	if c.ArchiveLimitGiB < 0 || c.ArchiveLimitGiB > 128 || c.ArchiveLimitGiB != 0 && c.Kind != "deluge" {
		return fail(400, "Set a ZIP or RAR video limit of 0 to 128 GiB for Deluge only")
	}
	if c.ReadOnlyDeluge && c.Kind != "deluge" {
		return fail(400, "Read-only Deluge mode requires a Deluge connection.")
	}
	if c.ProtectSeeding && c.Kind != "deluge" {
		return fail(400, "Seeding protection requires Deluge")
	}
	if c.AllowSubmissions && !slices.Contains(definition.Capabilities, adapter.SubmissionOptIn) {
		return fail(400, "This adapter does not support a separate submission grant")
	}
	if c.RSSHistoryDays < 0 || c.RSSHistoryDays > 30 || c.RSSHistoryDays > 0 && c.Kind != adapter.TorrentRSS {
		return fail(400, "Choose up to 30 days of history for a direct RSS source only")
	}
	if c.InspectPrivateEnclosures && c.Kind != "torznab" && (c.Kind != adapter.TorrentRSS || c.PrivateTrackerOrigin == "") {
		return fail(400, "Enclosure inspection requires Torznab or a private Torrent RSS source with a trusted tracker origin")
	}
	if c.PrivateTrackerOrigin != "" && ((c.Kind != "torznab" && c.Kind != adapter.TorrentRSS) || !adapter.ValidTrackerOrigin(c.PrivateTrackerOrigin)) {
		return fail(400, "Private trackers require a Torznab or torrent RSS source and an HTTPS origin without a path, query or credentials")
	}
	if c.FlareSolverrURL != "" && !slices.Contains(definition.Capabilities, "flaresolverr") {
		return fail(400, "This connection cannot use FlareSolverr")
	}
	if c.BindingRevision < 0 || c.BindingRevision > 0 && (c.BindingRevision >= c.Revision || !slices.Contains(definition.Capabilities, adapter.SearchCapability)) {
		return fail(400, "Invalid indexer binding revision")
	}
	if len(c.SourceTags) > 8 || len(c.SourceTags) > 0 && !slices.Contains(definition.Capabilities, adapter.SearchCapability) {
		return fail(400, "Only indexers can have tags, up to eight per source")
	}
	for i, tag := range c.SourceTags {
		if !sourceTag.MatchString(tag) || i > 0 && tag <= c.SourceTags[i-1] {
			return fail(400, "Use distinct indexer tags of up to 32 lowercase letters, digits, underscores or hyphens, starting with a letter or digit")
		}
	}
	if c.Priority < 0 || c.Priority > 50 || c.Priority != 0 && !slices.Contains(definition.Capabilities, adapter.SearchCapability) {
		return fail(400, "Choose priority 1 to 50 for a search source or clear it to use 25")
	}
	if c.InteractiveReserve < 0 || c.InteractiveReserve > c.HourlyQueries || c.InteractiveUsed < 0 || c.InteractiveUsed > c.QueriesUsed {
		return fail(400, "The manual query reserve must be between zero and the hourly limit.")
	}
	if c.HourlyQueries < 0 || c.HourlyQueries > 10000 || c.HourlyQueries > 0 && !slices.Contains(definition.Capabilities, adapter.SearchCapability) || c.QueriesUsed < 0 || c.QueriesUsed > 10000 {
		return fail(400, "Choose a search source and a query budget from 0 to 10000")
	}
	if c.SearchPages < 0 || c.SearchPages > contract.MaxSearchPages || c.SearchPages != 0 && !slices.Contains(definition.Capabilities, adapter.SearchCapability) {
		return fail(400, "Choose a search source and a limit between 1 and 100 pages or clear it for the default.")
	}
	if c.FeedUsed < 0 || c.PackUsed < 0 || c.TitleUsed < 0 || c.FeedUsed > c.QueriesUsed-c.InteractiveUsed || c.PackUsed > c.QueriesUsed-c.InteractiveUsed-c.FeedUsed || c.TitleUsed > c.QueriesUsed-c.InteractiveUsed-c.FeedUsed-c.PackUsed {
		return fail(400, "Invalid source usage counters")
	}
	if c.FeedHourlyLimit < 0 || c.FeedHourlyLimit > c.HourlyQueries-c.InteractiveReserve {
		return fail(400, "The feed limit cannot exceed the hourly queries available after the manual reserve.")
	}
	if c.FeedPages != 0 || c.ResumeFeed || c.FeedHourlyLimit != 0 {
		if _, ok := driver.(adapter.FeedReader); !ok || c.FeedPages < 0 || c.FeedPages > contract.MaxFeedPages {
			return fail(400, "Choose a feed source and a limit between 1 and 20 pages")
		}
	}
	if c.EpisodeQuery != "" && (!slices.Contains(definition.Capabilities, "media_categories") || !slices.Contains([]string{"1x02", "01x02", "tvsearch"}, c.EpisodeQuery)) {
		return fail(400, "Select a supported episode query format for this indexer")
	}
	if !validCategories(c.MovieCategory, c.AdditionalMovieCategories) || !validCategories(c.SeriesCategory, c.AdditionalSeriesCategories) {
		return fail(400, "Choose a primary category and up to seven distinct additional IDs between 1 and 9999999")
	}
	if c.MovieCategory != 0 || c.SeriesCategory != 0 {
		if !slices.Contains(definition.Capabilities, "media_categories") || c.MovieCategory < 0 || c.MovieCategory > 9999999 || c.SeriesCategory < 0 || c.SeriesCategory > 9999999 {
			return fail(400, "Choose valid movie and episode categories for a supported source")
		}
	}
	if len(c.Secret) > 4096 || len(c.Username) > 256 || strings.ContainsAny(c.Secret, "\x00\r\n") || strings.ContainsAny(c.Username, "\x00\r\n") {
		return fail(400, "Invalid credentials")
	}
	if c.HasRSSCookie != (c.RSSCookie != "") {
		return fail(400, "Invalid RSS credential")
	}
	auth := definition.Authentication
	valid := false
	switch {
	case c.RSSCookie != "":
		valid = c.Secret == "" && c.Username == "" && c.Kind == adapter.TorrentRSS && slices.Contains(auth, "cookie") && u.Scheme == "https" && adapter.ValidRSSCookie(c.RSSCookie)
		if !valid {
			return fail(400, "Use an HTTPS Torrent RSS endpoint and supply only cookie name=value pairs separated by a semicolon.")
		}
	case c.Username == "" && c.Secret == "":
		valid = slices.Contains(auth, "none")
	case c.Username == "" && c.Secret != "":
		valid = slices.Contains(auth, "api_key") || slices.Contains(auth, "password")
	case c.Username != "" && c.Secret != "":
		valid = slices.Contains(auth, "username_password")
	}
	if !valid {
		return fail(400, "Supply the credentials required by this adapter")
	}
	if err := driver.Validate(c.driverConnection()); err != nil {
		return fail(400, adapter.CleanTitle(c.driverConnection(), err.Error()))
	}
	return nil
}
func (s *Service) commit(next state) error {
	if err := s.persist(next); err != nil {
		return err
	}
	s.generation++
	return nil
}

func (s *Service) persist(next state) error {
	if s.path != "" {
		data, err := json.Marshal(next)
		if err != nil || len(data) > maxStateBytes {
			return fail(503, "Could not persist acquisition configuration")
		}
		if err := writeSnapshot(s.path, data); err != nil {
			return err
		}
	}
	s.state = next
	return nil
}
func writeSnapshot(path string, data []byte) error {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return fail(503, "Could not persist acquisition configuration")
	}
	f, err := os.CreateTemp(dir, ".acquisition-*")
	if err != nil {
		return fail(503, "Could not persist acquisition configuration")
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return fail(503, "Could not persist acquisition configuration")
	}
	return nil
}
func (s *Service) Connections() contract.AcquisitionConnections {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := contract.AcquisitionConnections{ClientsReadOnly: s.clientsReadOnly, Items: make([]contract.AcquisitionConnection, 0, len(s.state.Connections))}
	for _, c := range s.state.Connections {
		out.Items = append(out.Items, s.withHealth(c).publicConnection())
	}
	return out
}
func (s *Service) connection(id string) (savedConnection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.state.Connections {
		if c.ID == id {
			return s.withHealth(c), true
		}
	}
	return savedConnection{}, false
}
func (s *Service) Put(id string, in contract.AcquisitionConnectionWrite) (contract.AcquisitionConnection, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.clientsReadOnly {
		if in.AllowSubmissions || in.Kind == "deluge" && in.ReadOnlyDeluge != nil && !*in.ReadOnlyDeluge {
			return contract.AcquisitionConnection{}, fail(400, "Download submissions are disabled by CASK_CLIENTS_READ_ONLY.")
		}
		if in.Kind == "deluge" {
			in.ReadOnlyDeluge = new(true)
		}
	}
	if !ident.ValidV7(id) || in.Revision < 0 || in.ClearSecret && (in.Secret != "" || in.RSSCookie != "") || in.Secret != "" && in.RSSCookie != "" {
		return contract.AcquisitionConnection{}, fail(400, "Invalid connection update")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Connections = slices.Clone(s.state.Connections)
	pos := -1
	var old savedConnection
	for i, c := range next.Connections {
		if c.ID == id {
			pos = i
			old = c
			break
		}
	}
	if old.Revision != in.Revision {
		return contract.AcquisitionConnection{}, fail(412, "Connection changed; reload before saving")
	}
	in.FlareSolverrURL = strings.TrimSpace(in.FlareSolverrURL)
	secret, cookie := in.Secret, in.RSSCookie
	if secret == "" && cookie == "" && !in.ClearSecret && pos >= 0 {
		if old.HasSecret && in.FlareSolverrURL != old.FlareSolverrURL {
			return contract.AcquisitionConnection{}, fail(400, "Re-enter or clear the source API key when changing FlareSolverr")
		}
		if strings.TrimSpace(in.URL) != old.URL || in.Kind != old.Kind || in.Username != old.Username {
			return contract.AcquisitionConnection{}, fail(400, "Supply new credentials or explicitly clear credentials when changing the endpoint, type or username")
		}
		secret, cookie = old.Secret, old.RSSCookie
	}
	c := savedConnection{
		AcquisitionConnection: contract.AcquisitionConnection{
			ID: id, Name: strings.TrimSpace(in.Name), Kind: in.Kind, URL: strings.TrimSpace(in.URL),
			Enabled: in.Enabled, Username: in.Username, HasSecret: secret != "" || cookie != "", HasRSSCookie: cookie != "", Revision: old.Revision + 1,
			DownloadMapping:  in.DownloadMapping,
			DownloadFolders:  in.DownloadFolders,
			AllowSubmissions: in.AllowSubmissions, FlareSolverrURL: in.FlareSolverrURL, MovieCategory: in.MovieCategory, SeriesCategory: in.SeriesCategory,
		},
		Secret: secret, RSSCookie: cookie,
	}
	if in.ArchiveLimitGiB != nil {
		c.ArchiveLimitGiB = *in.ArchiveLimitGiB
	} else if old.ArchiveLimitGiB != 0 {
		if old.Kind != c.Kind || old.URL != c.URL {
			return contract.AcquisitionConnection{}, fail(400, "Confirm the archive limit when changing the client")
		}
		c.ArchiveLimitGiB = old.ArchiveLimitGiB
	}
	c.ReadOnlyDeluge = old.ReadOnlyDeluge
	if in.ReadOnlyDeluge != nil {
		c.ReadOnlyDeluge = *in.ReadOnlyDeluge
	}
	if in.ProtectSeeding != nil {
		c.ProtectSeeding = *in.ProtectSeeding
	} else if old.ProtectSeeding {
		if old.Kind != c.Kind || old.URL != c.URL {
			return contract.AcquisitionConnection{}, fail(400, "Confirm seeding protection when changing the client")
		}
		c.ProtectSeeding = true
	}
	c.AdditionalMovieCategories = sortedCategories(in.AdditionalMovieCategories)
	c.AdditionalSeriesCategories = sortedCategories(in.AdditionalSeriesCategories)
	if in.PrivateTrackerOrigin != nil {
		c.PrivateTrackerOrigin = strings.TrimSpace(*in.PrivateTrackerOrigin)
		if strings.HasPrefix(c.PrivateTrackerOrigin, "https://") {
			c.PrivateTrackerOrigin = strings.TrimSuffix(c.PrivateTrackerOrigin, "/")
		}
	} else if old.PrivateTrackerOrigin != "" {
		if old.Kind != c.Kind || old.URL != c.URL {
			return contract.AcquisitionConnection{}, fail(400, "Confirm the private tracker setting when changing the source")
		}
		c.PrivateTrackerOrigin = old.PrivateTrackerOrigin
	}
	if in.InspectPrivateEnclosures != nil {
		c.InspectPrivateEnclosures = *in.InspectPrivateEnclosures
	} else if c.Kind == old.Kind && c.URL == old.URL && c.PrivateTrackerOrigin == old.PrivateTrackerOrigin {
		c.InspectPrivateEnclosures = old.InspectPrivateEnclosures
	}
	if in.RSSHistoryDays != nil {
		c.RSSHistoryDays = *in.RSSHistoryDays
	} else if c.Kind == old.Kind && c.URL == old.URL {
		c.RSSHistoryDays = old.RSSHistoryDays
	}
	c.SearchPages = in.SearchPages
	c.FeedPages = in.FeedPages
	c.ResumeFeed = in.ResumeFeed
	c.EpisodeQuery = in.EpisodeQuery
	if in.SourceTags == nil && c.Kind == old.Kind {
		c.SourceTags = old.SourceTags
	} else if len(in.SourceTags) > 0 {
		c.SourceTags = slices.Clone(in.SourceTags)
		slices.Sort(c.SourceTags)
	}
	c.Priority = in.Priority
	c.HourlyQueries = in.HourlyQueries
	c.InteractiveReserve = in.InteractiveReserve
	c.FeedHourlyLimit = in.FeedHourlyLimit
	c.FeedUsed, c.PackUsed, c.TitleUsed = old.FeedUsed, old.PackUsed, old.TitleUsed
	c.InteractiveUsed = old.InteractiveUsed
	c.QueriesUsed, c.BudgetHour = old.QueriesUsed, old.BudgetHour
	c.Instance = old.Instance
	if pos < 0 {
		instance, err := ident.NewV7()
		if err != nil {
			return contract.AcquisitionConnection{}, fail(503, "Could not allocate connection identity")
		}
		c.Instance = instance
	}
	if err := s.validate(c); err != nil {
		return contract.AcquisitionConnection{}, err
	}
	for _, other := range next.Connections {
		if other.ID != id && other.Kind == c.Kind && strings.TrimRight(other.URL, "/") == strings.TrimRight(c.URL, "/") {
			return contract.AcquisitionConnection{}, fail(409, "This endpoint is already configured for that adapter")
		}
	}
	if pos < 0 {
		if len(next.Connections) >= maxConnections {
			return contract.AcquisitionConnection{}, fail(409, "Acquisition connection limit reached")
		}
		next.Connections = append(next.Connections, c)
	} else {
		comparison := c
		comparison.Revision = old.Revision
		comparison.BindingRevision = old.BindingRevision
		comparison.SourceTags = old.SourceTags
		if reflect.DeepEqual(comparison, old) {
			if slices.Equal(c.SourceTags, old.SourceTags) {
				return old.usageAt(s.budgetNow()).publicConnection(), nil
			}
			c.BindingRevision = old.bindingRevision()
		}
		next.Connections[pos] = c
	}
	if err := s.commit(next); err != nil {
		return contract.AcquisitionConnection{}, err
	}
	if old.RSSHistoryDays > 0 && c.BindingRevision == 0 {
		s.clearRSSLocked(id)
	}
	return c.usageAt(s.budgetNow()).publicConnection(), nil
}
func (s *Service) Delete(id string, revision int) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	next.Connections = make([]savedConnection, 0, len(s.state.Connections))
	for _, c := range s.state.Connections {
		if c.ID == id {
			if c.Revision != revision {
				return fail(412, "Connection changed; reload before removing")
			}
			continue
		}
		next.Connections = append(next.Connections, c)
	}
	if len(next.Connections) == len(s.state.Connections) {
		return fail(404, "Connection not found")
	}
	if err := s.commit(next); err != nil {
		return err
	}
	s.clearRSSLocked(id)
	return nil
}
func (s *Service) selectConnections(predicate func(savedConnection) bool) ([]savedConnection, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []savedConnection{}
	for _, c := range s.state.Connections {
		if c.Enabled && predicate(c) {
			out = append(out, c)
		}
	}
	return out, s.generation
}
func status(c savedConnection, count int, truncated bool, err error) contract.AcquisitionSourceStatus {
	st := contract.AcquisitionSourceStatus{ConnectionID: c.ID, Name: c.Name, Status: "connected", Count: count, Truncated: truncated}
	if err != nil {
		st.Status = "unavailable"
		st.Message = adapter.CleanTitle(c.driverConnection(), err.Error())
	}
	return st
}
func (c savedConnection) readTimeout() time.Duration {
	if c.FlareSolverrURL != "" {
		return 35 * time.Second
	}
	return sourceTimeout
}

// Probe a new draft without storing its secret, resolving a saved credential
// or touching the health and query counters of any configured indexer.
func (s *Service) detectCategories(ctx context.Context, in contract.CategoryProbe) (contract.CategoryMapping, error) {
	var none contract.CategoryMapping
	if in.Kind != "torznab" && in.Kind != "newznab" {
		return none, fail(400, "Select Torznab or Newznab")
	}
	c := savedConnection{AcquisitionConnection: contract.AcquisitionConnection{Name: "Draft", Kind: in.Kind, URL: strings.TrimSpace(in.URL), FlareSolverrURL: strings.TrimSpace(in.FlareSolverrURL), HasSecret: in.Secret != ""}, Secret: in.Secret}
	if err := s.validate(c); err != nil {
		return none, err
	}
	driver, _, _ := s.registry.Get(in.Kind)
	searcher, ok := driver.(adapter.Searcher)
	if !ok {
		return none, fail(400, "Source does not advertise categories")
	}
	ctx, cancel := context.WithTimeout(ctx, c.readTimeout())
	defer cancel()
	caps, err := searcher.Capabilities(ctx, c.driverConnection())
	if err != nil {
		return none, fail(503, "Could not read categories. Check the endpoint, credentials and connection method.")
	}
	return caps.Mapping, nil
}

func (s *Service) Probe(ctx context.Context, id string) (contract.AcquisitionProbe, error) {
	c, ok := s.connection(id)
	if !ok {
		return contract.AcquisitionProbe{}, fail(404, "Connection not found")
	}
	ctx, cancel := context.WithTimeout(ctx, c.readTimeout())
	defer cancel()
	driver, _, _ := s.registry.Get(c.Kind)
	out := contract.AcquisitionProbe{Reachable: true}
	if d, ok := driver.(adapter.Searcher); ok {
		if err := s.cooldown(c); err != nil {
			return contract.AcquisitionProbe{Message: err.Error()}, nil
		}
		caps, err := d.Capabilities(ctx, c.driverConnection())
		s.observeSource(ctx, c, sourceProbe, err)
		if err != nil {
			return contract.AcquisitionProbe{Message: adapter.CleanTitle(c.driverConnection(), err.Error())}, nil
		}
		out.Capabilities = &caps
		out.Message = "Capabilities reachable; search is required to verify search credentials."
		if c.FlareSolverrURL != "" {
			out.Message = "Capabilities reached through FlareSolverr. Run a search to verify source credentials."
		}
	}
	if _, ok := driver.(adapter.Observer); ok {
		items, _, err := s.transfers(ctx, c)
		if err != nil {
			return contract.AcquisitionProbe{Message: adapter.CleanTitle(c.driverConnection(), err.Error())}, nil
		}
		n := len(items)
		out.ObservedTransfers = &n
		if out.Message != "" {
			out.Message += " Transfer queue reachable"
		} else {
			out.Message = "Transfer queue reachable"
		}
	}
	return out, nil
}
func (c savedConnection) rank() int {
	if c.Priority == 0 {
		return 25
	}
	return c.Priority
}

func (s *Service) Search(ctx context.Context, q string, source string, category, limit, offset int) (contract.AcquisitionSearchResult, error) {
	q = strings.TrimSpace(q)
	if q == "" || len(q) > 200 || strings.ContainsAny(q, "\x00\r\n") || category < 0 || category > 9999999 || limit < 1 || limit > 50 || offset < 0 || offset > 5000 {
		return contract.AcquisitionSearchResult{}, fail(400, "Invalid release search")
	}
	tag, byTag := strings.CutPrefix(source, "tag:")
	if byTag && !sourceTag.MatchString(tag) || !byTag && source != "" && !ident.ValidV7(source) {
		return contract.AcquisitionSearchResult{}, fail(400, "Invalid source")
	}
	cs, _ := s.selectConnections(func(c savedConnection) bool {
		return s.registry.Supports(c.Kind, adapter.SearchCapability) && (source == "" || c.ID == source || byTag && slices.Contains(c.SourceTags, tag))
	})
	if source != "" && len(cs) == 0 {
		return contract.AcquisitionSearchResult{}, fail(404, "Enabled indexer not found")
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].rank() < cs[j].rank() })
	out := contract.AcquisitionSearchResult{Items: []contract.AcquisitionRelease{}, Sources: []contract.AcquisitionSourceStatus{}, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	type result struct {
		items  []contract.AcquisitionRelease
		status contract.AcquisitionSourceStatus
	}
	results := make([]result, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, c.readTimeout())
			defer cancel()
			items, truncated, err := s.search(ctx, c, q, category, limit, offset)
			results[i] = result{items, status(c, len(items), truncated, err)}
		})
	}
	wg.Wait()
	for _, r := range results {
		out.Items = append(out.Items, r.items...)
		out.Sources = append(out.Sources, r.status)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Priority != b.Priority {
			return a.Priority < b.Priority
		}
		return a.PublishedAt > b.PublishedAt
	})
	return out, nil
}
func (s *Service) queueSnapshot(ctx context.Context, observed string) (contract.AcquisitionTransferOverview, error) {
	// A nonblocking cache hit keeps simultaneous clients from opening many
	// sessions. A slow refresh never holds the configuration mutex.
	if !s.queueMu.TryLock() {
		return contract.AcquisitionTransferOverview{}, fail(503, "Queue refresh in progress; try again shortly")
	}
	defer s.queueMu.Unlock()
	cs, generation := s.selectConnections(func(c savedConnection) bool { return s.registry.Supports(c.Kind, adapter.ObserveCapability) })
	if observed != "" {
		if s.queueGeneration != generation || observed != s.queueCache.ObservedAt || time.Since(s.queueAt) > 2*time.Minute {
			return contract.AcquisitionTransferOverview{}, fail(409, "The queue changed. Refresh transfers to start again.")
		}
		return s.queueCache, nil
	}
	if s.queueGeneration == generation && !s.queueAt.IsZero() && time.Since(s.queueAt) < 10*time.Second {
		return s.queueCache, nil
	}
	out := contract.AcquisitionTransferOverview{Items: []contract.AcquisitionTransfer{}, Sources: []contract.AcquisitionSourceStatus{}, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	type result struct {
		items  []contract.AcquisitionTransfer
		status contract.AcquisitionSourceStatus
	}
	results := make([]result, len(cs))
	var wg sync.WaitGroup
	for i, c := range cs {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
			defer cancel()
			items, truncated, err := s.transfers(ctx, c)
			results[i] = result{items, status(c, len(items), truncated, err)}
		})
	}
	wg.Wait()
	// A browser navigating away can cancel the client requests. Do not
	// cache that interruption as an outage for the next Activity view.
	if err := ctx.Err(); err != nil {
		return contract.AcquisitionTransferOverview{}, err
	}
	for _, r := range results {
		out.Items = append(out.Items, r.items...)
		out.Sources = append(out.Sources, r.status)
	}
	s.recordTransfers(cs, &out)
	s.queueCache = out
	s.queueAt = time.Now()
	s.queueGeneration = generation
	return out, nil
}
