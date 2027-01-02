// Package contract defines acquisition's HTTP boundary.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
)

// ObservationID identifies the same client item across queue and fulfillment views
// without exposing the private transfer identifier to the browser.
func ObservationID(source, identity string) string {
	sum := sha256.Sum256([]byte(source + "\x00" + identity))
	return hex.EncodeToString(sum[:])
}

const DefaultSearchPages = 10
const MaxSearchPages = 100

type AcquisitionConnectionConfig struct {
	SourceTags                 []string `json:"source_tags,omitzero" maxItems:"8" uniqueItems:"true" doc:"Local indexer tags for manual search. Each uses 1 to 32 lowercase letters, digits, hyphens or underscores. Omit to retain on edit, send an empty list to clear."`
	RSSHistoryDays             *int     `json:"rss_history_days,omitempty" minimum:"0" maximum:"30" doc:"Direct RSS only. Allow manual and scheduled searches to use past listings for this many days. Zero disables history. Changing the source clears saved listings."`
	InspectPrivateEnclosures   *bool    `json:"inspect_private_enclosures,omitempty" doc:"Torznab or private Torrent RSS. Allow matching searches and previews to inspect same-origin torrent files without an advertised v1 hash. Trackers may count these requests."`
	ArchiveLimitGiB            *int     `json:"archive_limit_gib,omitempty" minimum:"0" maximum:"128" doc:"Deluge only. Maximum GiB per video extracted from ZIP or RAR. Zero disables extraction. Omit to retain the previous setting."`
	ReadOnlyDeluge             *bool    `json:"read_only_deluge,omitempty" doc:"Allow observation, reviewed imports and explicitly watched requests only. Blocks new downloads and cross-seeding. Omit to retain the current setting."`
	ProtectSeeding             *bool    `json:"protect_seeding,omitempty" doc:"Deluge only. Disable ratio stops and removals on newly submitted torrents. Omit to retain the previous setting."`
	AdditionalMovieCategories  []int    `json:"additional_movie_categories,omitempty" maxItems:"7" uniqueItems:"true" doc:"Extra movie category IDs sent alongside movie_category. Requires a primary ID."`
	AdditionalSeriesCategories []int    `json:"additional_series_categories,omitempty" maxItems:"7" uniqueItems:"true" doc:"Extra TV category IDs sent alongside series_category. Requires a primary ID."`
	Priority                   int      `json:"priority,omitempty" minimum:"0" maximum:"50" doc:"Lower values rank first in manual source results. Zero uses 25. Does not reassign automatic rules."`
	DownloadMapping
	DownloadFolders
	AllowSubmissions     bool    `json:"allow_submissions,omitempty" doc:"Allow this opt-in client to receive new downloads. Queue observation alone does not grant write access."`
	PrivateTrackerOrigin *string `json:"private_tracker_origin,omitempty" maxLength:"300" doc:"Private Torznab or Torrent RSS. Trust one HTTPS tracker origin without a path or credentials. Omit to preserve, send an empty string to disable."`
	FlareSolverrURL      string  `json:"flaresolverr_url,omitempty" maxLength:"2048" doc:"Optional trusted FlareSolverr endpoint for this XML source. Receives search URLs including any source API key."`
	InteractiveReserve   int     `json:"interactive_reserve,omitempty" minimum:"0" maximum:"10000" doc:"Queries per UTC hour reserved for manual searches, manual release checks and rule previews. Cannot exceed the hourly budget."`
	FeedHourlyLimit      int     `json:"feed_hourly_limit,omitempty" minimum:"0" maximum:"10000" doc:"Cap scheduled feed pages within the automatic query budget. Zero shares the whole automatic budget."`
	HourlyQueries        int     `json:"hourly_queries,omitempty" minimum:"0" maximum:"10000" doc:"Search and feed page budget per UTC hour. Zero disables the limit."`
	MovieCategory        int     `json:"movie_category,omitempty" minimum:"0" maximum:"9999999" doc:"Category ID sent on native movie searches. Zero leaves the search unfiltered."`
	ResumeFeed           bool    `json:"resume_feed,omitempty" doc:"Resume a missed release window over up to five scheduled checks."`
	SearchPages          int     `json:"search_pages,omitempty" minimum:"0" maximum:"100" doc:"Maximum pages of 50 listings per native movie or TV query. Zero uses ten pages. Each page counts against the source budget."`
	FeedPages            int     `json:"feed_pages,omitempty" minimum:"0" maximum:"20" doc:"Maximum pages of 50 recent releases read per check. Zero uses four pages."`
	EpisodeQuery         string  `json:"episode_query,omitempty" enum:"1x02,01x02,tvsearch" doc:"Omit for S01E02. Use x labels for single episodes up to 99 or tvsearch for structured title, season and episode parameters."`
	SeriesCategory       int     `json:"series_category,omitempty" minimum:"0" maximum:"9999999" doc:"Category ID sent on native episode searches. Zero leaves the search unfiltered."`
	Name                 string  `json:"name" minLength:"1" maxLength:"100"`
	Kind                 string  `json:"kind" pattern:"^[a-z][a-z0-9_-]{0,63}$" doc:"Registered acquisition adapter ID; list available adapters to discover supported kinds"`
	URL                  string  `json:"url" minLength:"1" maxLength:"2048"`
	Enabled              bool    `json:"is_enabled"`
	Username             string  `json:"username,omitempty" maxLength:"256"`
	RSSCookie            string  `json:"rss_cookie,omitempty" maxLength:"4096" writeOnly:"true" doc:"Cookie header value for an HTTPS Torrent RSS feed and its same-origin torrent files. Mutually exclusive with secret. Omit both to retain the credential."`
	Secret               string  `json:"secret,omitempty" maxLength:"4096" writeOnly:"true" doc:"API key or password; omit on edit to retain existing credentials"`
	ClearSecret          bool    `json:"clear_secret,omitempty" doc:"Explicitly remove a saved credential"`
}
type AcquisitionConnectionWrite struct {
	AcquisitionConnectionConfig
	Revision int `json:"revision"`
}
type SourceCheck struct {
	LastSuccess string `json:"last_success,omitempty" format:"date-time"`
	LastFailure string `json:"last_failure,omitempty" format:"date-time"`
	Failures    int    `json:"consecutive_failures" minimum:"0"`
	Failure     string `json:"failure,omitempty" enum:"credentials,timeout,unavailable,rate_limit"`
}
type SourceHealth struct {
	RetryAt  string       `json:"retry_at,omitempty" format:"date-time" doc:"Earliest retry after an indexer HTTP 429. Past timestamps do not block requests."`
	Download *SourceCheck `json:"download,omitempty"`
	Search   *SourceCheck `json:"search,omitempty"`
	Feed     *SourceCheck `json:"feed,omitempty"`
	Probe    *SourceCheck `json:"probe,omitempty"`
}
type AcquisitionConnection struct {
	SourceTags                 []string      `json:"source_tags,omitempty" maxItems:"8" uniqueItems:"true" doc:"Local tags for manual indexer searches."`
	RSSHistoryDays             int           `json:"rss_history_days,omitempty" minimum:"0" maximum:"30" doc:"Configured search history for a direct RSS source, in days."`
	InspectPrivateEnclosures   bool          `json:"inspect_private_enclosures,omitempty" doc:"Torznab or private Torrent RSS. Allow matching searches and previews to inspect same-origin torrent files without an advertised v1 hash. Trackers may count these requests."`
	ArchiveLimitGiB            int           `json:"archive_limit_gib,omitempty" doc:"Maximum extracted video size in GiB for Deluge. Disabled by default."`
	ReadOnlyDeluge             bool          `json:"read_only_deluge,omitempty" doc:"Allow observation, reviewed imports and explicitly watched requests only."`
	ProtectSeeding             bool          `json:"protect_seeding,omitempty" doc:"Disable ratio stops and removals when creating Deluge torrents."`
	AdditionalMovieCategories  []int         `json:"additional_movie_categories,omitempty" maxItems:"7" uniqueItems:"true" doc:"Extra movie category IDs sent alongside movie_category. Requires a primary ID."`
	AdditionalSeriesCategories []int         `json:"additional_series_categories,omitempty" maxItems:"7" uniqueItems:"true" doc:"Extra TV category IDs sent alongside series_category. Requires a primary ID."`
	Priority                   int           `json:"priority,omitempty" minimum:"0" maximum:"50" doc:"Lower values rank first in manual source results. Zero uses 25. Does not reassign automatic rules."`
	FeedUsed                   int           `json:"feed_used,omitempty" minimum:"0" doc:"Scheduled feed pages charged this UTC hour."`
	PackUsed                   int           `json:"pack_used,omitempty" minimum:"0" doc:"Automatic season pack queries charged this UTC hour."`
	TitleUsed                  int           `json:"title_used,omitempty" minimum:"0" doc:"Automatic movie and episode queries charged this UTC hour."`
	InteractiveUsed            int           `json:"interactive_used,omitempty" minimum:"0" doc:"Manual queries charged against this hour’s total."`
	QueriesUsed                int           `json:"queries_used,omitempty" doc:"Queries charged in the current UTC hour."`
	Health                     *SourceHealth `json:"health,omitempty" doc:"Last observed indexer results for this configuration. Tests, searches and feed checks are independent."`
	DownloadMapping
	DownloadFolders
	AllowSubmissions     bool   `json:"allow_submissions,omitempty" doc:"Allow this opt-in client to receive new magnet downloads. Queue observation alone does not grant write access."`
	PrivateTrackerOrigin string `json:"private_tracker_origin,omitempty" maxLength:"300" doc:"Trusted HTTPS tracker origin for private Torznab or Torrent RSS files."`
	FlareSolverrURL      string `json:"flaresolverr_url,omitempty" maxLength:"2048" doc:"Optional trusted FlareSolverr endpoint for this XML source. Receives search URLs including any source API key."`
	InteractiveReserve   int    `json:"interactive_reserve,omitempty" minimum:"0" maximum:"10000" doc:"Queries per UTC hour reserved for manual searches, manual release checks and rule previews. Cannot exceed the hourly budget."`
	FeedHourlyLimit      int    `json:"feed_hourly_limit,omitempty" minimum:"0" maximum:"10000" doc:"Cap scheduled feed pages within the automatic query budget. Zero shares the whole automatic budget."`
	HourlyQueries        int    `json:"hourly_queries,omitempty" minimum:"0" maximum:"10000" doc:"Search and feed page budget per UTC hour. Zero disables the limit."`
	MovieCategory        int    `json:"movie_category,omitempty" minimum:"0" maximum:"9999999" doc:"Category ID sent on native movie searches. Zero leaves the search unfiltered."`
	ResumeFeed           bool   `json:"resume_feed,omitempty" doc:"Resume a missed release window over up to five scheduled checks."`
	SearchPages          int    `json:"search_pages,omitempty" minimum:"0" maximum:"100" doc:"Maximum pages of 50 listings per native movie or TV query. Zero uses ten pages. Each page counts against the source budget."`
	FeedPages            int    `json:"feed_pages,omitempty" minimum:"0" maximum:"20" doc:"Maximum pages of 50 recent releases read per check. Zero uses four pages."`
	EpisodeQuery         string `json:"episode_query,omitempty" enum:"1x02,01x02,tvsearch" doc:"Omit for S01E02. Use x labels for single episodes up to 99 or tvsearch for structured title, season and episode parameters."`
	SeriesCategory       int    `json:"series_category,omitempty" minimum:"0" maximum:"9999999" doc:"Category ID sent on native episode searches. Zero leaves the search unfiltered."`
	ID                   string `json:"id" format:"uuid"`
	Name                 string `json:"name"`
	Kind                 string `json:"kind" pattern:"^[a-z][a-z0-9_-]{0,63}$" doc:"Registered acquisition adapter ID; list available adapters to discover supported kinds"`
	URL                  string `json:"url"`
	Enabled              bool   `json:"is_enabled"`
	Username             string `json:"username,omitempty"`
	HasRSSCookie         bool   `json:"has_rss_cookie,omitempty" doc:"Uses a stored cookie for the RSS feed and same-origin enclosures."`
	HasSecret            bool   `json:"has_secret"`
	Revision             int    `json:"revision"`
}
type AcquisitionConnections struct {
	ClientsReadOnly bool                    `json:"clients_read_only,omitempty" doc:"The operator has blocked new download submissions and cross-seeding for all clients. Existing saved permissions are inactive."`
	Items           []AcquisitionConnection `json:"items"`
}
type AcquisitionCategory struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type CategoryProbe struct {
	Kind            string `json:"kind" enum:"torznab,newznab"`
	URL             string `json:"url" minLength:"1" maxLength:"2048"`
	Secret          string `json:"secret,omitempty" writeOnly:"true" maxLength:"4096"`
	FlareSolverrURL string `json:"flaresolverr_url,omitempty" maxLength:"2048"`
}
type CategoryMapping struct {
	Movie  int `json:"movie_category,omitempty" minimum:"1" maximum:"9999999" doc:"Unambiguous top-level movie category, if advertised."`
	Series int `json:"series_category,omitempty" minimum:"1" maximum:"9999999" doc:"Unambiguous top-level TV category, if advertised."`
}
type AcquisitionCapabilities struct {
	Mapping     CategoryMapping       `json:"mapping,omitempty,omitzero"`
	Search      bool                  `json:"search"`
	MovieSearch bool                  `json:"movie_search"`
	TVSearch    bool                  `json:"tv_search"`
	MaxResults  int                   `json:"max_results,omitempty"`
	Categories  []AcquisitionCategory `json:"categories"`
}
type AcquisitionProbe struct {
	Reachable         bool                     `json:"reachable"`
	Message           string                   `json:"message"`
	Capabilities      *AcquisitionCapabilities `json:"capabilities,omitempty"`
	ObservedTransfers *int                     `json:"observed_transfers,omitempty"`
}
type AcquisitionSourceStatus struct {
	ConnectionID string `json:"connection_id" format:"uuid"`
	Name         string `json:"name"`
	Status       string `json:"status" enum:"connected,unavailable"`
	Message      string `json:"message,omitempty"`
	Count        int    `json:"count"`
	Truncated    bool   `json:"is_truncated"`
}
type AcquisitionRelease struct {
	RSSLastSeen  string `json:"rss_last_seen,omitempty" format:"date-time" doc:"Last observed in a previous feed response. Seeder counts are from that observation."`
	Priority     int    `json:"priority,omitempty" minimum:"0" maximum:"50" doc:"Lower values rank first in manual source results. Zero uses 25. Does not reassign automatic rules."`
	ID           string `json:"id" doc:"Opaque observation ID, not an acquisition command or download URL"`
	ConnectionID string `json:"connection_id" format:"uuid"`
	SourceName   string `json:"source_name"`
	Protocol     string `json:"protocol" pattern:"^[a-z][a-z0-9_-]{0,63}$" doc:"Adapter-reported protocol identifier"`
	Title        string `json:"title"`
	SizeBytes    *int64 `json:"size_bytes,omitempty"`
	PublishedAt  string `json:"published_at,omitempty" format:"date-time"`
	Seeders      *int   `json:"seeders,omitempty"`
	Categories   []int  `json:"categories"`
}
type AcquisitionSearchResult struct {
	Items      []AcquisitionRelease      `json:"items"`
	Sources    []AcquisitionSourceStatus `json:"sources"`
	ObservedAt string                    `json:"observed_at" format:"date-time"`
}
type TransferBuffer struct {
	Peers      *int    `json:"peers,omitempty" minimum:"0" doc:"Connected peers, when reported by the torrent client."`
	Downloaded int64   `json:"downloaded,omitempty" minimum:"0"`
	Bytes      int64   `json:"bytes,omitempty" minimum:"1"`
	Verified   int     `json:"verified" minimum:"0"`
	Required   int     `json:"required" minimum:"1"`
	Complete   bool    `json:"complete"`
	Progress   float64 `json:"progress" minimum:"0" maximum:"1"`
	Container  string  `json:"container"`
}
type AcquisitionTransfer struct {
	Buffer                 *TransferBuffer  `json:"buffer,omitempty" doc:"Initial and trailing pieces verified for an early playback preview."`
	CanImportDeluge        bool             `json:"can_import_deluge,omitempty" doc:"Deluge reports this transfer complete. An administrator can check for matching Wanted monitors and approved requests."`
	CanCrossSeed           bool             `json:"can_cross_seed,omitempty"`
	SeedingGoal            *SeedingProgress `json:"seeding_goal,omitempty"`
	SeedingSeconds         *int64           `json:"seeding_seconds,omitempty" minimum:"0" doc:"Cumulative seeding time reported by the client."`
	RatioAction            string           `json:"ratio_action,omitempty" enum:"continue,pause,remove,stop" doc:"Observed Deluge ratio rule. Stop indicates an unknown removal setting. Omitted if the stop setting is unknown."`
	StopRatio              *float64         `json:"stop_ratio,omitempty" minimum:"0" doc:"Observed share ratio threshold when a ratio stop is enabled."`
	Label                  string           `json:"label,omitempty" doc:"Client-reported transfer label when available."`
	Category               string           `json:"category,omitempty" doc:"Transfer category reported by the client."`
	AddedAt                string           `json:"added_at,omitempty" format:"date-time" doc:"Time the client added the transfer, when known."`
	ID                     string           `json:"id"`
	ConnectionID           string           `json:"connection_id" format:"uuid"`
	SourceName             string           `json:"source_name"`
	Protocol               string           `json:"protocol" pattern:"^[a-z][a-z0-9_-]{0,63}$" doc:"Adapter-reported protocol identifier"`
	Title                  string           `json:"title"`
	Status                 string           `json:"status" enum:"queued,downloading,paused,checking,seeding,completed,failed,unknown"`
	Progress               *float64         `json:"progress,omitempty" minimum:"0" maximum:"1"`
	SizeBytes              *int64           `json:"size_bytes,omitempty"`
	DownloadBytesPerSecond *int64           `json:"download_bytes_per_second,omitempty"`
	UploadBytesPerSecond   *int64           `json:"upload_bytes_per_second,omitempty" minimum:"0" doc:"Current torrent upload speed in bytes per second when reported."`
	UploadedBytes          *int64           `json:"uploaded_bytes,omitempty" minimum:"0" doc:"Total bytes uploaded for the torrent according to the client."`
	ShareRatio             *float64         `json:"share_ratio,omitempty" minimum:"0" doc:"Client-reported torrent share ratio. Unknown or infinite ratios are omitted."`
	ETASeconds             *int64           `json:"eta_seconds,omitempty"`
}
type TransferChange struct {
	SeedingGoal    *SeedingProgress `json:"seeding_goal,omitempty"`
	SeedingSeconds *int64           `json:"seeding_seconds,omitempty" minimum:"0"`
	RatioAction    string           `json:"ratio_action,omitempty" enum:"continue,pause,remove,stop" doc:"Deluge ratio rule at observation time."`
	StopRatio      *float64         `json:"stop_ratio,omitempty" minimum:"0"`
	ID             string           `json:"id" doc:"Opaque transfer ID shared with the queue."`
	ConnectionID   string           `json:"connection_id" format:"uuid"`
	SourceName     string           `json:"source_name"`
	Title          string           `json:"title"`
	Label          string           `json:"label,omitempty"`
	Category       string           `json:"category,omitempty" doc:"Transfer category reported by the client."`
	Status         string           `json:"status"`
	ShareRatio     *float64         `json:"share_ratio,omitempty" minimum:"0"`
	ObservedAt     string           `json:"observed_at" format:"date-time"`
}
type AcquisitionTransferOverview struct {
	CrossSeeding   bool                      `json:"cross_seeding,omitempty"`
	History        []TransferChange          `json:"history,omitempty" doc:"Up to 50 recent matching torrent state and ratio changes on paged reads. Includes jobs no longer present."`
	HistoryUnsaved bool                      `json:"history_unsaved,omitempty"`
	Total          *int                      `json:"total,omitempty" doc:"Matches across the observed snapshot when paging is requested."`
	Items          []AcquisitionTransfer     `json:"items"`
	Sources        []AcquisitionSourceStatus `json:"sources"`
	ObservedAt     string                    `json:"observed_at" format:"date-time"`
}
type AcquisitionAck struct {
	Accepted bool `json:"accepted"`
}

// AcquisitionAdapter is the public configuration manifest for an installed
// adapter. Protocol and capability identifiers are deliberately open strings.
type AcquisitionAdapter struct {
	ID              string   `json:"id" pattern:"^[a-z][a-z0-9_-]{0,63}$"`
	Name            string   `json:"name"`
	Protocols       []string `json:"protocols" nullable:"false"`
	Capabilities    []string `json:"capabilities" nullable:"false"`
	EndpointExample string   `json:"endpoint_example"`
	EndpointHelp    string   `json:"endpoint_help"`
	EndpointSchemes []string `json:"endpoint_schemes" nullable:"false"`
	Authentication  []string `json:"authentication" nullable:"false" doc:"Supported credential shapes: none, api_key, password, username_password, cookie"`
}
type AcquisitionAdapters struct {
	ManagedVPN  bool                 `json:"managed_vpn,omitempty"`
	SourceProxy bool                 `json:"source_proxy,omitempty" doc:"A proxy is configured for indexer and feed requests. This does not verify VPN connectivity."`
	Items       []AcquisitionAdapter `json:"items" nullable:"false"`
}
