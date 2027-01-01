// Package contract is the HTTP representation of media discovery and requests.
package contract

import catalog "github.com/flagon-io/cask/services/catalog/contract"

type MovieWindow struct {
	Region string `json:"region" pattern:"^[A-Z]{2}$"`
	Type   string `json:"type" enum:"premiere,limited,theatrical,digital,physical,tv"`
}
type MovieDate struct {
	Type string `json:"type" enum:"premiere,limited,theatrical,digital,physical,tv"`
	Date string `json:"date" format:"date"`
}
type PackSpan struct {
	MatchTitles      bool   `json:"match_titles,omitempty" doc:"Verify exact episode names as well as provider IDs before using the pack."`
	TitleKey         string `json:"title_key,omitempty" doc:"Season-specific fingerprint of the selected episode title. Empty for numbered-only matches."`
	BoxEpisodeCounts []int  `json:"box_episode_counts,omitempty" maxItems:"10" doc:"When box set inspection is enabled, expected regular episode counts in included season order."`
	Listed           []int  `json:"listed,omitempty" maxItems:"10" doc:"Exact season list for an enumerated release. Absent for inclusive ranges."`
	First            int    `json:"first" minimum:"1" maximum:"999"`
	Last             int    `json:"last" minimum:"2" maximum:"999"`
	Snapshot         string `json:"snapshot" doc:"Fingerprint of the reviewed episode identities across all included seasons."`
}

type Media struct {
	OriginalLanguage  string               `json:"original_language,omitempty" doc:"Original language code from the metadata provider, when supported."`
	UseLinkedSeries   bool                 `json:"use_linked_series,omitempty" doc:"Use the manually linked title-and-year series folder for episode imports. Requires a verified link and filenames without TMDB tags."`
	DailyMapping      *DailyMapping        `json:"daily_mapping,omitempty" doc:"Reviewed part order for ambiguous same-day broadcasts."`
	PackSpan          *PackSpan            `json:"pack_span,omitempty" doc:"Full seasons covered by a shared multi-season release."`
	BatchFirstEpisode int                  `json:"batch_first_episode,omitempty" minimum:"2" maximum:"9999" doc:"First season episode for a mapped batch with continuing episode numbers. Omitted for seasons starting at one."`
	BatchEpisodes     []int                `json:"batch_episodes,omitempty" maxItems:"250" doc:"Season episode at each absolute release position in a reviewed batch. Zero marks a skipped special."`
	MovieEdition      string               `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated" doc:"Require one explicit movie edition in both the release and the imported filename."`
	FilenameTemplate  string               `json:"filename_template,omitempty" maxLength:"96" doc:"Optional filename stem for monitored imports. Start with {title}, optionally use {year} and {id}, and end TV names with {episode}."`
	AbsolutePackStart int                  `json:"absolute_pack_start,omitempty" minimum:"0" maximum:"9999" doc:"First absolute release in an explicit partial-season batch. Omit for full-season coverage."`
	AbsolutePackEnd   int                  `json:"absolute_pack_end,omitempty" minimum:"0" maximum:"9999" doc:"Last absolute release number in the reviewed batch."`
	AbsolutePosition  int                  `json:"absolute_position,omitempty" doc:"Individual TMDB release number for a nonconsecutive season. Overrides the season offset."`
	AbsoluteGroup     string               `json:"absolute_group,omitempty" doc:"Reviewed TMDB absolute episode group."`
	AbsoluteEpisodeID int                  `json:"absolute_episode_id,omitempty" doc:"TMDB episode identity pinned to the reviewed absolute number."`
	AbsoluteStart     int                  `json:"absolute_start,omitempty" minimum:"0" maximum:"9999" doc:"Absolute release number of episode one in this season. Zero disables absolute matching."`
	DailyTitle        string               `json:"daily_title,omitempty" doc:"Normalized episode name required immediately after the date when unnumbered broadcasts share one day."`
	DailyEpisodeID    int                  `json:"daily_episode_id,omitempty" doc:"Pinned TMDB episode ID for a shared broadcast date. Without a daily title, require the exact season and episode number."`
	DailyPart         int                  `json:"daily_part,omitempty" doc:"Explicit provider or reviewed part for episodes sharing one air date."`
	Daily             bool                 `json:"daily,omitempty" doc:"Match a single TV release by air date and explicit part when required."`
	SearchTitle       string               `json:"search_title,omitempty" maxLength:"150" doc:"Optional series name used by the indexer. Matches must include the same TMDB ID."`
	AllowDateOnly     bool                 `json:"allow_date_only,omitempty" doc:"When TVmaze omits the airtime, wait until the verified air date has ended in every time zone."`
	TVMazeID          int                  `json:"tvmaze_id,omitempty" doc:"TVmaze show selected through the series TVDB identity for automatic scheduling."`
	TVMazeEpisodeID   int                  `json:"tvmaze_episode_id,omitempty" doc:"Verified TVmaze episode identity."`
	BroadcastAt       string               `json:"broadcast_at,omitempty" doc:"Confirmed UTC episode broadcast timestamp from TVmaze. Empty when no precise time was confirmed."`
	AirTime           *AirTime             `json:"air_time,omitempty" doc:"Local broadcast schedule for a direct episode monitor."`
	RequestQuota      *QuotaUsage          `json:"request_quota,omitempty" doc:"Only the viewing member's current request limit for this kind."`
	MonitoredMovie    bool                 `json:"monitored_movie,omitempty" doc:"Cask already monitors this movie, preventing another request."`
	SearchWindow      *MovieWindow         `json:"search_window,omitempty" doc:"Regional release required for automatic searches after approval."`
	SearchDate        string               `json:"search_date,omitempty" doc:"Announced date for the automatic movie search window, if known."`
	RequestBlocked    bool                 `json:"request_blocked,omitempty"`
	MovieWindow       *MovieWindow         `json:"movie_window,omitempty" doc:"Regional release selected for a direct movie monitor."`
	DateRegion        string               `json:"date_region,omitempty"`
	MovieDates        []MovieDate          `json:"movie_dates,omitempty" maxItems:"6"`
	RequestedSeasons  []int                `json:"requested_seasons,omitempty" doc:"Seasons with pending or approved requests. Zero denotes specials."`
	HasSpecials       bool                 `json:"has_specials,omitempty"`
	SeasonNumbers     []int                `json:"season_numbers,omitempty"`
	CollectionID      int                  `json:"collection_id,omitempty"`
	CollectionName    string               `json:"collection_name,omitempty"`
	Players           []catalog.PlayerLink `json:"players,omitempty"`
	SeasonNumber      int                  `json:"season_number,omitempty"`
	EpisodeEnd        int                  `json:"episode_end,omitempty" doc:"Inclusive last episode for a combined file"`
	EpisodeNumber     int                  `json:"episode_number,omitempty"`
	Kind              string               `json:"kind" enum:"movie,series"`
	TMDBID            int                  `json:"tmdbId" minimum:"1"`
	TVDBID            int                  `json:"tvdbId,omitempty"`
	Availability      string               `json:"availability,omitempty" enum:"on_server,managed,no_match,unknown" doc:"Observed identity match, visible only to authorized catalog viewers"`
	Title             string               `json:"title"`
	ReleaseDate       string               `json:"release_date,omitempty" doc:"Movie premiere or series first air date (YYYY-MM-DD)"`
	Year              string               `json:"year,omitempty"`
	Overview          string               `json:"overview,omitempty"`
	PosterURL         string               `json:"posterUrl,omitempty"`
	BackdropURL       string               `json:"backdropUrl,omitempty"`
	Genres            []string             `json:"genres,omitempty"`
	Rating            float64              `json:"rating,omitempty" minimum:"0" maximum:"10"`
	RuntimeMinutes    int                  `json:"runtimeMinutes,omitempty"`
	SeasonCount       int                  `json:"seasonCount,omitempty"`
	RequestStatus     string               `json:"requestStatus,omitempty" enum:"pending,approved" doc:"Active Cask request status, without requester identity"`
}
type SearchResult struct {
	Items      []Media `json:"items"`
	Page       int     `json:"page"`
	TotalPages int     `json:"totalPages"`
}
type Settings struct {
	StreamPolicy         string `json:"stream_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Temporary playback permission, separate from download approval."`
	FourKPolicy          string `json:"four_k_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Current viewer's 4K permission when separate request qualities are enabled."`
	ManagedByEnvironment bool   `json:"managed_by_environment,omitempty"`
	Configured           bool   `json:"configured"`
	RequestPolicy        string `json:"requestPolicy,omitempty" enum:"approval_required,auto_approve,disabled"`
	NotificationBacklog  *int   `json:"notificationBacklog,omitempty" doc:"Unacknowledged request events, visible to administrators"`
}
type SettingsInput struct {
	Token string `json:"token" maxLength:"4096" writeOnly:"true" doc:"TMDB API Read Access Token; empty clears the saved token"`
}
type SeasonBatchInput struct {
	RequestQuality       string                `json:"request_quality,omitempty" enum:"standard,4k" doc:"Standard permits 720p and 1080p. 4K requires 2160p. Omitted legacy requests keep the original automation rule."`
	SubtitleRequirements []SubtitleRequirement `json:"subtitle_requirements,omitempty" nullable:"false" maxItems:"5" uniqueItems:"true" doc:"Optional subtitle requirements for every selected season."`
	TMDBID               int                   `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Seasons              []int                 `json:"seasons" nullable:"false" minItems:"1" maxItems:"20" uniqueItems:"true" doc:"Listed season numbers, including zero only for specials."`
}
type SeasonBatchResult struct {
	Created []Request `json:"created" nullable:"false" maxItems:"20"`
}

type RequestInput struct {
	RequestQuality       string                `json:"request_quality,omitempty" enum:"standard,4k" doc:"Standard permits 720p and 1080p. 4K requires 2160p. Omitted legacy requests keep the original automation rule."`
	SubtitleRequirements []SubtitleRequirement `json:"subtitle_requirements,omitempty" nullable:"false" maxItems:"5" uniqueItems:"true" doc:"Optional subtitle requirements for the requested title or season."`
	Season               *int                  `json:"season,omitempty" minimum:"0" maximum:"999" doc:"One listed season. Zero selects specials. Omit for a whole title."`
	Kind                 string                `json:"kind" enum:"movie,series"`
	TMDBID               int                   `json:"tmdbId" minimum:"1" maximum:"2147483647"`
}
type EpisodeProgress struct {
	Tracked   int  `json:"tracked" doc:"Monitored episodes, including each episode in combined files. This is not the number announced."`
	Available int  `json:"available"`
	Upcoming  int  `json:"upcoming"`
	Attention int  `json:"attention"`
	Paused    int  `json:"paused"`
	Searching int  `json:"searching"`
	Submitted int  `json:"submitted"`
	Active    int  `json:"active"`
	Following bool `json:"following"`
}
type Request struct {
	DelugeFollow         *DelugeFollow         `json:"deluge_follow,omitempty" doc:"Administrator view of the optional queue watch for this request."`
	RequestQuality       string                `json:"request_quality,omitempty" enum:"standard,4k" doc:"Standard permits 720p and 1080p. 4K requires 2160p. Omitted legacy requests keep the original automation rule."`
	SubtitleRequirements []SubtitleRequirement `json:"subtitle_requirements,omitempty" nullable:"false" maxItems:"5" uniqueItems:"true" doc:"Subtitle tracks requested by the member. Availability depends on the selected local file."`
	EpisodeProgress      *EpisodeProgress      `json:"episode_progress,omitempty"`
	Season               *int                  `json:"season,omitempty" minimum:"0" maximum:"999" doc:"One listed season. Zero selects specials. Omit for a whole title."`
	NeedsReply           bool                  `json:"needs_reply,omitempty"`
	LastMessageAt        string                `json:"last_message_at,omitempty" format:"date-time"`
	ConversationCount    int                   `json:"conversation_count,omitempty"`
	OpenIssue            string                `json:"open_issue,omitempty" enum:"playback,audio,subtitles,file,other"`
	ID                   string                `json:"id"`
	Media                Media                 `json:"media"`
	RequestedBy          string                `json:"requestedBy"`
	Status               string                `json:"status" enum:"pending,approved,declined,cancelled"`
	CreatedAt            string                `json:"createdAt" format:"date-time"`
	UpdatedAt            string                `json:"updatedAt" format:"date-time"`
	ApprovalMode         string                `json:"approvalMode,omitempty" enum:"manual,automatic"`
	Fulfillment          *Fulfillment          `json:"fulfillment,omitempty"`
}
type QuotaUsage struct {
	Openings []string `json:"openings,omitempty" maxItems:"20" doc:"UTC times at which additional slots open beyond the current remaining allowance, in order. Assumes no further requests."`
	Kind     string   `json:"kind" enum:"movie,series"`
	Days     int      `json:"days"`
	Limit    int      `json:"limit"`
	Used     int      `json:"used"`
	NextSlot string   `json:"next_slot,omitempty" format:"date-time"`
}
type RequestList struct {
	Quotas []QuotaUsage `json:"quotas,omitempty" doc:"Only the current member's active limits, before list filters."`
	Items  []Request    `json:"items"`
	Total  int          `json:"total"`
	Offset int          `json:"offset"`
	Limit  int          `json:"limit"`
}
type Decision struct {
	Status string `json:"status" enum:"approved,declined,cancelled"`
}

type RequestQuota struct {
	Days   int `json:"days" minimum:"1" maximum:"365" doc:"Rolling window of 24-hour days."`
	Movies int `json:"movies" minimum:"0" maximum:"5000" doc:"Movie requests per member. Zero is unlimited."`
	Series int `json:"series" minimum:"0" maximum:"5000" doc:"Series requests per member. Zero is unlimited."`
}
type RequestGrant struct {
	InheritDownload bool          `json:"inherit_download,omitempty" doc:"Keep the household download default when overriding only streaming."`
	StreamPolicy    string        `json:"stream_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Temporary playback permission, separate from download approval."`
	FourKPolicy     string        `json:"four_k_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Override the 4K permission for this member. Omit to inherit."`
	Quota           *RequestQuota `json:"quota,omitempty" doc:"Override both default limits. Omit to inherit."`
	Subject         string        `json:"subject" minLength:"1" maxLength:"256"`
	Policy          string        `json:"policy" enum:"approval_required,auto_approve,disabled"`
}
type RequestPolicy struct {
	StreamPolicy     string         `json:"stream_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Temporary playback permission, separate from download approval."`
	FourKPolicy      string         `json:"four_k_policy,omitempty" enum:"approval_required,auto_approve,disabled" doc:"Enable separate standard and 4K requests by setting the member 4K policy. Omit for legacy automation."`
	Quota            *RequestQuota  `json:"quota,omitempty" doc:"Default limits per member. Administrators are exempt."`
	MemberDefault    string         `json:"memberDefault" enum:"approval_required,auto_approve,disabled"`
	AdminAutoApprove bool           `json:"adminAutoApprove"`
	Grants           []RequestGrant `json:"grants" maxItems:"100"`
}

// WatchProvider describes a regional streaming catalog, not a playback source.
type WatchProvider struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	LogoURL string `json:"logo_url,omitempty"`
}
type WatchProviders struct {
	Region string          `json:"region"`
	Items  []WatchProvider `json:"items"`
}

// Collection lists individual films in original release order.
// Large public list and collection responses have a separate transport
// budget. A collection write must be able to return its entire receipt.
const MaxMovieSourceBytes = 16 << 20

type Collection struct {
	ID    int               `json:"id"`
	Name  string            `json:"name"`
	Items []CollectionMovie `json:"items" nullable:"false" maxItems:"5000"`
}
type CollectionMovie struct {
	Media     Media `json:"media"`
	Monitored bool  `json:"monitored,omitempty"`
}
type CollectionSelection struct {
	RequestQuality       string                `json:"request_quality,omitempty" enum:"standard,4k" doc:"Standard permits 720p and 1080p. 4K requires 2160p. Omitted legacy requests keep the original automation rule."`
	SubtitleRequirements []SubtitleRequirement `json:"subtitle_requirements,omitempty" nullable:"false" maxItems:"5" uniqueItems:"true" doc:"Optional subtitle requirements for each newly requested movie."`
	MovieIDs             []int                 `json:"movie_ids" minItems:"1" maxItems:"5000" uniqueItems:"true"`
}
type CollectionResult struct {
	Created []Request `json:"created" nullable:"false"`
	Skipped []int     `json:"skipped" nullable:"false"`
}

// MemberGrantWrite only changes the selected subject. Omit Grant to inherit
// defaults and Expected when the account had no override at read time.
type MemberGrantWrite struct {
	Subject  string        `json:"subject" minLength:"1" maxLength:"256"`
	Expected *RequestGrant `json:"expected,omitempty"`
	Grant    *RequestGrant `json:"grant,omitempty"`
}
