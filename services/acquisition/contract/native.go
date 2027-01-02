package contract

// PackExclusion uses the original selecting monitor as the release key scope.
type PackExclusion struct {
	Scope string `json:"scope"`
	Key   string `json:"key"`
}

// MovieSearch is constructed by Discovery for a preview or approved job.
type MovieSearch struct {
	// Count the complete consecutive season, including unselected episodes.
	// Zero leaves full-season ranges ineligible.
	SeasonEpisodeCount int `json:"season_episode_count,omitempty"`

	StreamOnly       bool            `json:"stream_only,omitempty"`
	OriginalLanguage string          `json:"original_language,omitempty"`
	WaitedMinutes    int             `json:"waited_minutes,omitempty"`
	MovieEdition     string          `json:"movie_edition,omitempty"`
	SkippedPacks     []PackExclusion `json:"skipped_packs,omitempty"`
	// Private to Discovery and Acquisition. Listing IDs remain bound to the
	// current request even when a prior monitor supplied the exclusions.
	ReleaseScope      string     `json:"release_scope,omitempty"`
	SkipKeys          []string   `json:"skip_keys,omitempty"`
	MappedBatch       bool       `json:"mapped_batch,omitempty"`
	AbsolutePackStart int        `json:"absolute_pack_start,omitempty"`
	AbsoluteEnd       int        `json:"absolute_end,omitempty"`
	Absolute          int        `json:"absolute,omitempty"`
	DailyTitle        string     `json:"daily_title,omitempty"`
	DailyPart         int        `json:"daily_part,omitempty"`
	AirDate           string     `json:"air_date,omitempty"`
	RuntimeMinutes    int        `json:"runtime_minutes,omitempty"`
	EpisodeEnd        int        `json:"episode_end,omitempty"`
	BoxTitleKeys      []string   `json:"box_title_keys,omitempty"`
	BoxEpisodeCounts  []int      `json:"box_episode_counts,omitempty"`
	PackSeasons       []int      `json:"pack_seasons,omitempty"`
	PackFirstSeason   int        `json:"pack_first_season,omitempty"`
	PackLastSeason    int        `json:"pack_last_season,omitempty"`
	SeasonPack        bool       `json:"season_pack,omitempty"`
	Season            int        `json:"season,omitempty"`
	Episode           int        `json:"episode,omitempty"`
	TMDBID            int        `json:"tmdb_id"`
	Rule              *MovieRule `json:"rule,omitempty"`
	Title             string     `json:"title"`
	Year              string     `json:"year"`
	Quality           string     `json:"quality"`
	RequestID         string     `json:"request_id"`
}
type MovieSelection struct {
	Quality        string `json:"quality" enum:"480p,576p,720p,1080p,2160p"`
	ReleaseID      string `json:"release_id" pattern:"^[a-f0-9]{64}$"`
	ClientID       string `json:"client_id" format:"uuid"`
	ClientRevision int    `json:"client_revision" minimum:"1"`
}
type MovieWrite struct {
	MovieSelection
	Revision int `json:"revision"`
}
type MovieDispatch struct {
	DispatchID string         `json:"dispatch_id,omitempty"`
	Search     MovieSearch    `json:"search"`
	Selection  MovieSelection `json:"selection"`
}
type ScoreContribution struct {
	Label  string `json:"label"`
	Points int    `json:"points"`
}

type MovieCandidate struct {
	QualityTier    int                 `json:"quality_tier,omitempty" minimum:"1" maximum:"14" doc:"Position in the source and resolution order, starting at one."`
	VerifiedBoxSet bool                `json:"verified_box_set,omitempty" doc:"The torrent file list covers every expected regular episode exactly once."`
	RSSLastSeen    string              `json:"rss_last_seen,omitempty" format:"date-time" doc:"Last observed in a previous feed response. Seeder counts are from that observation."`
	Priority       int                 `json:"priority,omitempty" minimum:"0" maximum:"50" doc:"Lower values rank first in manual source results. Zero uses 25. Does not reassign automatic rules."`
	ReleaseKey     string              `json:"release_key,omitempty" doc:"Opaque content identity scoped to an automated monitor"`
	Protocol       string              `json:"protocol,omitempty"`
	Score          int                 `json:"score,omitempty" doc:"Sum of the matched format weights"`
	Breakdown      []ScoreContribution `json:"breakdown,omitempty"`
	Quality        string              `json:"quality,omitempty" enum:"480p,576p,720p,1080p,2160p"`
	ID             string              `json:"id"`
	Source         string              `json:"source"`
	Title          string              `json:"title"`
	SizeBytes      int64               `json:"size_bytes"`
	Seeders        int                 `json:"seeders"`
}
type MovieClient struct {
	Protocol string `json:"protocol,omitempty"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int    `json:"revision"`
}

// ReleaseRejection counts the first failed check per release. Raw rejected
// titles, URLs and provider details stay inside acquisition.
type ReleaseRejection struct {
	Reason string `json:"reason" enum:"protocol,identity,missing_id,runtime,runtime_size,delayed,unknown_age,size,seeders,title,format,resolution,quality_source,codec,settings,score,language,audio,edition,excluded,format_required,format_blocked,previously_skipped,box_set"`
	Count  int    `json:"count" minimum:"1"`
}

type MovieOptions struct {
	WaitSupported      bool               `json:"wait_supported,omitempty"`
	PendingWaitMinutes int                `json:"pending_wait_minutes,omitempty" doc:"Earliest source window with a qualifying release, measured from first discovery."`
	EligibleCount      int                `json:"eligible_count,omitempty" doc:"Matches before limiting ranked results. Manual searches count distinct releases before the top 50 per source."`
	PagesRead          int                `json:"pages_read,omitempty" doc:"Successful indexer pages read across all searches."`
	SearchLimited      bool               `json:"search_limited,omitempty" doc:"At least one query stopped because of the page limit or a non-advancing source."`
	QueryRetryAt       string             `json:"query_retry_at,omitempty" format:"date-time" doc:"Earliest retry after a source quota or rate limit, before any client submission."`
	RetryAt            string             `json:"retry_at,omitempty" format:"date-time" doc:"Earliest time a delayed release can qualify."`
	Skipped            []ReleaseRejection `json:"skipped,omitempty"`
	Items              []MovieCandidate   `json:"items" nullable:"false"`
	Clients            []MovieClient      `json:"clients" nullable:"false"`
	Sources            int                `json:"sources"`
	Unavailable        int                `json:"unavailable"`
}
type MovieResult struct {
	PreviewID string `json:"preview_id,omitempty"`
	// Private candidate for explicit review only. Never a confirmed add.
	ReviewHash    string `json:"review_hash,omitempty"`
	DispatchID    string `json:"dispatch_id,omitempty"`
	QueryRetryAt  string `json:"query_retry_at,omitempty" format:"date-time" doc:"Earliest retry after a source quota or rate limit, before any client submission."`
	ClientBinding string `json:"client_binding,omitempty"`
	Status        string `json:"status"`
	Message       string `json:"message"`
	Hash          string `json:"hash,omitempty"`
}

// ExistingTransfer is the opaque Activity row selected for a read-only check.
type ExistingTransfer struct {
	ClientID   string `json:"client_id" format:"uuid"`
	TransferID string `json:"transfer_id" pattern:"^[a-f0-9]{64}$"`
}

// DelugeSnapshot is internal. Never return the raw lookup or paths to a browser.
type DelugeSnapshot struct {
	Lookup   TransferLookup `json:"lookup"`
	File     TransferFile   `json:"file"`
	Filename string         `json:"filename,omitempty"`
}

// TransferLookup and TransferFile are private service messages. Never expose
// hashes or download paths in browser responses or job status.
type TransferLookup struct {
	SelectedDeluge bool   `json:"selected_deluge,omitempty"`
	BoxTitleKey    string `json:"box_title_key,omitempty"`
	MovieTitle     string `json:"movie_title,omitempty"`
	MovieYear      string `json:"movie_year,omitempty"`
	MovieEdition   string `json:"movie_edition,omitempty"`
	Absolute       int    `json:"absolute,omitempty"`
	Season         int    `json:"season,omitempty"`
	Episode        int    `json:"episode,omitempty"`
	ClientBinding  string `json:"client_binding,omitempty"`
	ClientID       string `json:"client_id"`
	ClientRevision int    `json:"client_revision"`
	Hash           string `json:"hash"`
}

// TorrentPresence is internal. Only a complete response from the pinned client
// can establish absence. An unavailable client must never authorize a retry.
type TorrentPresence struct {
	Absent bool `json:"absent"`
}

// TorrentVideo is internal client evidence. Only the sanitized name and size
// can appear in an administrator review. Paths never come from the browser.
type TorrentVideo struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size"`
}

type TransferFile struct {
	SkippedVideos    bool           `json:"skipped_videos,omitempty"`
	ArchivePartSizes []int64        `json:"archive_part_sizes,omitempty"`
	ArchiveLimitGiB  int            `json:"archive_limit_gib,omitempty"`
	Videos           []TorrentVideo `json:"videos,omitempty"`
	Paused           bool           `json:"is_paused,omitempty"`
	ActiveProgress   *float64       `json:"active_progress,omitempty"`
	Usenet           bool           `json:"usenet,omitempty"`
	DownloadMapping
	Status    string `json:"status"`
	Directory string `json:"directory,omitempty"`
	Path      string `json:"path,omitempty"`
	Size      int64  `json:"size,omitempty"`
}
