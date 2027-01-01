package contract

import (
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

type Episode struct {
	LocalPlayback  bool                 `json:"local_playback,omitempty"`
	Players        []catalog.PlayerLink `json:"players,omitempty"`
	Tracked        bool                 `json:"tracked,omitempty" doc:"An existing Cask monitor covers this episode. Only included in administrator coverage checks."`
	DailyReview    string               `json:"daily_review,omitempty" doc:"Administrator review token for ambiguous broadcasts sharing an air date."`
	ProviderID     int                  `json:"-"`
	Availability   string               `json:"availability,omitempty" enum:"on_server,managed,no_match,unknown" doc:"Episode inventory status, only when requested with catalog access."`
	RuntimeMinutes int                  `json:"runtime_minutes,omitempty"`
	Number         int                  `json:"number"`
	Name           string               `json:"name"`
	AirDate        string               `json:"air_date,omitempty"`
}
type Season struct {
	Number   int       `json:"number"`
	Episodes []Episode `json:"episodes" nullable:"false"`
}

type EpisodePositions struct {
	FirstEpisode int   `json:"first_episode,omitempty" doc:"First TMDB episode number for continuing seasons. Defaults to 1."`
	Season       int   `json:"season"`
	Positions    []int `json:"positions" nullable:"false" maxItems:"2000" doc:"Absolute release numbers in regular episode order, starting at first_episode or episode one."`
}

type AbsoluteOrder struct {
	Irregular []EpisodePositions `json:"irregular,omitempty" doc:"Complete seasons requiring individual release numbers instead of a constant offset."`
	GroupID   string             `json:"group_id"`
	Seasons   []SeasonNumbering  `json:"seasons" nullable:"false" doc:"Seasons with consecutive TMDB absolute positions. Checked against episode identities before use."`
}

type AbsoluteGroupOption struct {
	GroupID string `json:"group_id"`
	Name    string `json:"name"`
}

type SeriesSearchOptions struct {
	AbsoluteBlocks []AbsoluteGroupOption `json:"absolute_blocks,omitempty" doc:"Independently numbered sequences within this order. Preview one using its complete group_id before saving."`
	AbsoluteGroups []AbsoluteGroupOption `json:"absolute_groups,omitempty" doc:"TMDB absolute orders available for explicit review. Choose a group_id to preview its numbering."`
	AbsoluteOrder  *AbsoluteOrder        `json:"absolute_order,omitempty"`
	TMDBID         int                   `json:"tmdb_id"`
	Titles         []string              `json:"titles" nullable:"false" maxItems:"20" doc:"Original and alternative series names for review. Choosing one requires an exact TMDB release ID."`
	Numbering      []SeasonNumbering     `json:"numbering" nullable:"false" doc:"Continuous regular-season numbering estimates, excluding specials. Review before use."`
}

type SeasonNumbering struct {
	FirstEpisode int `json:"first_episode,omitempty" doc:"First TMDB episode number for continuing seasons. Defaults to 1."`
	Season       int `json:"season"`
	Episodes     int `json:"episodes"`
	First        int `json:"first"`
}
type AirTime struct {
	LocalTime string `json:"local_time" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$" doc:"Local broadcast time in 24-hour HH:MM format."`
	TimeZone  string `json:"time_zone" minLength:"1" maxLength:"64" doc:"IANA zone, for example America/Denver, or UTC."`
}
type SeriesStart struct {
	Season  int `json:"season" minimum:"1" maximum:"999"`
	Episode int `json:"episode" minimum:"1" maximum:"9999"`
}

type FutureRoute struct {
	Tag      string `json:"tag" pattern:"^[a-z0-9][a-z0-9_-]{0,31}$"`
	Revision int    `json:"revision" minimum:"1" doc:"Reviewed quality profile list revision. Future additions use the latest profile mapped to this tag."`
}

type FutureRouteStatus struct {
	Tag     string `json:"tag"`
	Profile string `json:"profile,omitempty"`
	Quality string `json:"quality,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type MovieFollow struct {
	AutoExtension bool               `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the video extension and retain the original as a backup. Requires upgrades. Missing-file recovery still requires approval."`
	MovieEdition  string             `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated" doc:"Require one explicit movie edition in both the release and the imported filename."`
	FutureRoute   *FutureRouteStatus `json:"future_route,omitempty"`
	ID            string             `json:"id"`
	Revision      int                `json:"revision"`
	Source        string             `json:"source" enum:"list,collection"`
	SourceID      int                `json:"source_id"`
	Name          string             `json:"name"`
	Quality       string             `json:"quality"`
	Import        bool               `json:"import"`
	MovieWindow   *MovieWindow       `json:"movie_window,omitempty"`
	NextCheck     string             `json:"next_check" format:"date-time"`
	CheckedAt     string             `json:"checked_at" format:"date-time"`
	Added         int                `json:"added"`
	Skipped       int                `json:"skipped"`
	Waiting       int                `json:"waiting"`
	Problem       string             `json:"problem,omitempty"`
}

type SonarrMonitorSelection struct {
	Selection catalog.SonarrSelection `json:"selection"`
	Rule      acquisition.MovieRule   `json:"rule"`
}

type ManagerSelection struct {
	PreferPacks bool                     `json:"prefer_packs,omitempty" doc:"Prefer complete season packs on the paused series subscriptions. Requires library imports."`
	Items       []catalog.WantedIdentity `json:"items" minItems:"1" maxItems:"20"`
	MovieRule   *acquisition.MovieRule   `json:"movie_rule,omitempty"`
	SeriesRule  *acquisition.MovieRule   `json:"series_rule,omitempty"`
}

type MovieMonitorSelection struct {
	AutoExtension    bool                  `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the video extension and retain the original as a backup. Requires upgrades. Missing-file recovery still requires approval."`
	MovieEdition     string                `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated" doc:"Require one explicit movie edition in both the release and the imported filename."`
	FutureRoute      *FutureRoute          `json:"future_route,omitempty" doc:"Optional automatic quality route for new subscription additions only. Changing the mapping affects later additions."`
	Follow           bool                  `json:"follow,omitempty" doc:"Monitor new movies added to this source daily. Pass an empty movie_ids array for future additions only."`
	Source           string                `json:"source" enum:"list,collection"`
	SourceID         int                   `json:"source_id" minimum:"1" maximum:"2147483647"`
	MovieIDs         []int                 `json:"movie_ids" nullable:"false" maxItems:"5000" uniqueItems:"true"`
	Rule             acquisition.MovieRule `json:"rule"`
	FilenameTemplate string                `json:"filename_template,omitempty" maxLength:"96"`
	MovieWindow      *MovieWindow          `json:"movie_window,omitempty"`
	AutoReplace      bool                  `json:"auto_replace,omitempty"`
	Upgrade          bool                  `json:"upgrade,omitempty"`
	UpgradeScore     int                   `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000"`
}

type PackSeason struct {
	Season   int   `json:"season" minimum:"2" maximum:"999"`
	Episodes []int `json:"episodes" minItems:"1" maxItems:"250" uniqueItems:"true"`
}

type DailyMapping struct {
	Review string `json:"review" pattern:"^[a-f0-9]{64}$" doc:"Current daily_review for the entire day."`
	Order  []int  `json:"order" nullable:"false" uniqueItems:"true" minItems:"2" maxItems:"99" doc:"Episode numbers in release part order, beginning with part 1. Include all broadcasts that day."`
}

type MonitorInput struct {
	StartPaused       bool                  `json:"start_paused,omitempty" doc:"Create individual monitors paused so an administrator can import an existing transfer before any automatic search."`
	ApproveRequestID  string                `json:"approve_request_id,omitempty" doc:"Approve a matching pending series or season request atomically with monitoring."`
	AutoExtension     bool                  `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the video extension and retain the original as a backup. Requires upgrades. Missing-file recovery still requires approval."`
	UseLinkedSeries   bool                  `json:"use_linked_series,omitempty" doc:"Use the manually linked title-and-year series folder for episode imports. Requires a verified link and filenames without TMDB tags."`
	DailyMapping      *DailyMapping         `json:"daily_mapping,omitempty" doc:"Explicit episode-to-part mapping for selected episodes on one ambiguous date."`
	MatchBoxTitles    bool                  `json:"match_box_titles,omitempty" doc:"Allow exact TMDB episode titles in explicit season folders in fully verified multi-season torrents."`
	InspectBoxSets    bool                  `json:"inspect_box_sets,omitempty" doc:"Inspect torrent file lists for multi-season releases without season labels. Matching previews and searches may count against tracker download limits."`
	ListedPack        bool                  `json:"listed_pack,omitempty" doc:"Require an explicit release list such as S02+S04 containing exactly the selected seasons."`
	AdditionalSeasons []PackSeason          `json:"additional_seasons,omitempty" maxItems:"9" doc:"Later seasons in ascending order. Unless listed_pack is set, the download includes every season through the last selection. Up to ten seasons and 250 selected episodes total."`
	AbsolutePositions []int                 `json:"absolute_positions,omitempty" maxItems:"2000" doc:"Reviewed release numbers for the full nonconsecutive TMDB season, in regular episode order."`
	MovieEdition      string                `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated" doc:"Require one explicit movie edition in both the release and the imported filename."`
	FutureRoute       *FutureRoute          `json:"future_route,omitempty" doc:"Optional automatic quality route for new subscription additions only. Changing the mapping affects later additions."`
	AbsolutePackStart int                   `json:"absolute_pack_start,omitempty" minimum:"0" maximum:"9999" doc:"First absolute release in an explicit partial-season batch. Omit for full-season coverage."`
	AbsolutePackEnd   int                   `json:"absolute_pack_end,omitempty" minimum:"0" maximum:"9999" doc:"Required last release number when using absolute numbering for a season pack. Rechecked against the current season."`
	StartAt           *SeriesStart          `json:"start_at,omitempty" doc:"Optional inclusive starting episode for follow_series. Earlier episodes and seasons are excluded from this subscription."`
	FilenameTemplate  string                `json:"filename_template,omitempty" maxLength:"96" doc:"Optional filename stem for monitored imports. Start with {title}, optionally use {year} and {id}, and end TV names with {episode}."`
	AbsoluteGroup     string                `json:"absolute_group,omitempty" maxLength:"49" doc:"Reviewed TMDB order ID, optionally followed by a colon and sequence ID. The saved numbering must match."`
	AbsoluteStart     int                   `json:"absolute_start,omitempty" minimum:"0" maximum:"9999" doc:"Release number for episode one, or the first reviewed position for a reordered season. Zero disables absolute matching."`
	Daily             bool                  `json:"daily,omitempty" doc:"Match a single TV release by air date and explicit part when required."`
	SearchTitle       string                `json:"search_title,omitempty" maxLength:"150" doc:"Optional series name used by the indexer. Matches must include the same TMDB ID."`
	AllowDateOnly     bool                  `json:"allow_date_only,omitempty" doc:"When TVmaze omits the airtime, wait until the verified air date has ended in every time zone."`
	AutomaticAirTime  bool                  `json:"automatic_air_time,omitempty" doc:"Use verified TVmaze broadcast timestamps for regular individual episodes and subscriptions."`
	AirTime           *AirTime              `json:"air_time,omitempty" doc:"Interpret episode dates at this local time. Individual episodes and subscriptions only. Omit for midnight UTC."`
	MovieWindow       *MovieWindow          `json:"movie_window,omitempty" doc:"Wait for the specified regional release. Omit to use the original date."`
	PreferPacks       bool                  `json:"prefer_packs,omitempty" doc:"For subscriptions with imports, try a season pack first for newly monitored fully aired seasons with multiple missing episodes."`
	Specials          bool                  `json:"specials,omitempty" doc:"Select individual TMDB specials explicitly with season zero. Never included in regular season subscriptions."`
	AutoReplace       bool                  `json:"auto_replace,omitempty" doc:"Try up to two alternatives on confirmed client failures per movie, episode or season pack. Requires imports. Preferred packs retry only if the client reports failure for every attached episode."`
	FromSeason        int                   `json:"from_season,omitempty" minimum:"1" maximum:"999" doc:"Start a series subscription at this regular season, inclusive. Omit for all regular seasons."`
	FollowSeries      bool                  `json:"follow_series,omitempty" doc:"Monitor regular seasons including future seasons. Omit season and episode selectors."`
	Upgrade           bool                  `json:"upgrade,omitempty" doc:"Watch each new monitor’s own imports for a better quality group, resolution or score, including future episodes."`
	UpgradeScore      int                   `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000" doc:"Stop at the quality cutoff and this minimum score. Zero targets quality alone."`
	Combined          bool                  `json:"combined,omitempty" doc:"Monitor one file covering exactly two to eight consecutive aired regular episodes. With daily matching, they must share a date and the file must identify the exact range."`
	SeasonPack        bool                  `json:"season_pack,omitempty" doc:"Download fully aired seasons or an explicit absolute range. Selecting fewer episodes than the download contains requires imports."`
	FollowSeason      bool                  `json:"follow_season,omitempty" doc:"Follow new episodes in this season. Requires selecting all announced episodes."`
	Kind              string                `json:"kind" enum:"movie,series"`
	TMDBID            int                   `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Season            int                   `json:"season,omitempty" minimum:"0" maximum:"999"`
	Episodes          []int                 `json:"episodes,omitempty" maxItems:"250"`
	Rule              acquisition.MovieRule `json:"rule"`
}
type MonitorRuleInput struct {
	AbsoluteStart *int                  `json:"absolute_start,omitempty" minimum:"0" maximum:"9999" doc:"Release number for episode one, or the first reviewed position for a reordered season. Zero disables absolute matching."`
	Daily         *bool                 `json:"daily,omitempty" doc:"Set true for daily episodes, false for numbered releases. Omit to preserve."`
	SearchTitle   *string               `json:"search_title,omitempty" maxLength:"150" doc:"Override the series name for this search. Empty restores the original title. Omit to preserve."`
	Rule          acquisition.MovieRule `json:"rule"`
}
type MonitorRuleWrite struct {
	MonitorRuleInput
	Revision int `json:"revision"`
}

type SkipGroup struct {
	SeasonPack bool             `json:"season_pack,omitempty"`
	ID         string           `json:"id" format:"uuid"`
	Revision   int              `json:"revision"`
	Media      Media            `json:"media"`
	Removed    bool             `json:"removed"`
	CanAllow   bool             `json:"can_allow"`
	Skipped    []SkippedRelease `json:"skipped" nullable:"false" maxItems:"20"`
}
type SkipPage struct {
	Items []SkipGroup `json:"items" nullable:"false"`
	Total int         `json:"total"`
}
type AllowSkip struct {
	Position int `json:"position" minimum:"1" maximum:"20"`
}
type AllowSkipWrite struct {
	AllowSkip
	Revision int `json:"revision"`
}
type SkippedRelease struct {
	Title     string `json:"title,omitempty"`
	Quality   string `json:"quality,omitempty"`
	Size      int64  `json:"size,omitempty"`
	When      string `json:"when,omitempty" format:"date-time"`
	Automatic bool   `json:"automatic"`
}

type MonitorFolder struct {
	Revision int    `json:"revision"`
	Token    string `json:"token"`
	Action   string `json:"action" enum:"create,create_series,use_empty"`
	Count    int    `json:"count" doc:"Number of monitors sharing the directory."`
	Backups  int    `json:"backups" doc:"Recorded backups that are not recovered by folder repair."`
}

type Monitor struct {
	FromManager           bool                   `json:"from_manager,omitempty" doc:"Originally staged from Radarr or Sonarr. Does not indicate current ownership."`
	ImportOnly            bool                   `json:"import_only,omitempty" doc:"This monitor uses an existing transfer only. To start upgrade searches select a source and writable client."`
	KeepBackups           int                    `json:"keep_backups,omitempty" minimum:"0" maximum:"19"`
	CanSetExtensionPolicy bool                   `json:"can_set_extension_policy,omitempty"`
	AutoExtension         bool                   `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the video extension and retain the original as a backup. Requires upgrades. Missing-file recovery still requires approval."`
	CanReviewFolder       bool                   `json:"can_review_folder,omitempty"`
	PackReplacementHold   string                 `json:"pack_replacement_hold,omitempty" doc:"Why a failed episode is not eligible for a shared replacement search."`
	CanArmPackStall       bool                   `json:"can_arm_pack_stall,omitempty" doc:"This active download can be reviewed for one shared stall replacement."`
	CanReplacePack        bool                   `json:"can_replace_pack,omitempty"`
	Metadata              *MetadataSchedule      `json:"metadata_schedule,omitempty"`
	SearchAfter           string                 `json:"search_after,omitempty" format:"date-time" doc:"Conservative search threshold when TVmaze confirms only the date."`
	AirsAt                string                 `json:"airs_at,omitempty" format:"date-time" doc:"Broadcast instant for a timed episode with a confirmed air date."`
	Tags                  []string               `json:"tags,omitempty" maxItems:"8"`
	TagRevision           int                    `json:"tag_revision,omitempty" minimum:"0"`
	CanReschedule         bool                   `json:"can_reschedule,omitempty" doc:"Active or paused individual movie search eligible for a new release date policy."`
	CanTryPack            bool                   `json:"can_try_pack,omitempty" doc:"Eligible for a one-time season pack search with matching episode monitors."`
	CanRebind             bool                   `json:"can_rebind,omitempty" doc:"Eligible for a reviewed change of indexer and download client."`
	Skipped               []SkippedRelease       `json:"skipped,omitempty" maxItems:"20"`
	CanAllow              bool                   `json:"can_allow,omitempty"`
	Staging               bool                   `json:"staging,omitempty"`
	Review                *CodecReview           `json:"review,omitempty"`
	CanAdopt              bool                   `json:"can_adopt,omitempty"`
	BackupCount           int                    `json:"backup_count,omitempty" doc:"Recorded backups including Trash. Versions verifies each file before use."`
	CanSwitch             bool                   `json:"can_switch,omitempty"`
	Switching             bool                   `json:"switching,omitempty"`
	RecoveryOnly          bool                   `json:"recovery_only,omitempty" doc:"Protect a reviewed library video at its current resolution without searching for upgrades."`
	Adopted               bool                   `json:"adopted,omitempty"`
	CanInspect            bool                   `json:"can_inspect,omitempty"`
	StreamState           string                 `json:"stream_state,omitempty" enum:"ok,no_audio,unknown"`
	StreamsChecked        string                 `json:"streams_checked,omitempty" format:"date-time"`
	FileState             string                 `json:"file_state,omitempty" enum:"verified,changed,missing,unavailable" doc:"Last completed check of the monitored library video"`
	ExtensionChange       string                 `json:"extension_change,omitempty" enum:"mkv,mp4,m4v,webm" doc:"A verified upgrade needs approval to change the file extension for this transfer only."`
	CanReacquireEpisode   bool                   `json:"can_reacquire_episode,omitempty" doc:"This missing pack member can leave its shared transfer and search for one replacement episode."`
	CanReacquire          bool                   `json:"can_reacquire,omitempty" doc:"A checked missing video can be searched for again with explicit approval."`
	Reacquiring           bool                   `json:"reacquiring,omitempty" doc:"This search or transfer is for a missing file."`
	CanRestore            bool                   `json:"can_restore,omitempty"`
	AutoReplace           bool                   `json:"auto_replace,omitempty"`
	BlockedReleases       int                    `json:"blocked_releases,omitempty"`
	CanSplitPack          bool                   `json:"can_split_pack,omitempty" doc:"This failed pack episode can return to individual searches."`
	CanArmStall           bool                   `json:"can_arm_stall,omitempty"`
	ReplaceStall          bool                   `json:"replace_stall,omitempty" doc:"Search once for another release if this download shows no active progress for two hours after approval."`
	CanReplace            bool                   `json:"can_replace,omitempty"`
	Stalled               bool                   `json:"stalled,omitempty"`
	Upgrade               bool                   `json:"upgrade,omitempty"`
	UpgradeScore          int                    `json:"upgrade_score,omitempty"`
	InstalledTier         int                    `json:"installed_tier,omitempty" doc:"One-based quality group under this monitor's fixed rule."`
	InstalledQuality      string                 `json:"installed_quality,omitempty"`
	InstalledScore        int                    `json:"installed_score,omitempty"`
	SeasonPack            bool                   `json:"season_pack,omitempty"`
	PackRequired          bool                   `json:"pack_removal_blocked,omitempty" doc:"Other episode monitors still rely on this sole record of the pack submission."`
	Rule                  *acquisition.MovieRule `json:"rule,omitempty" doc:"Current search settings for this individual monitor"`
	ID                    string                 `json:"id" format:"uuid"`
	Media                 Media                  `json:"media"`
	EpisodeName           string                 `json:"episode_name,omitempty"`
	Quality               string                 `json:"quality"`
	Fulfillment           Fulfillment            `json:"fulfillment"`
}
type SeasonFollow struct {
	UpgradeGroup      string                         `json:"upgrade_group,omitempty" doc:"Source and resolution group targeted by automatic upgrades."`
	Sonarr            *catalog.SonarrSubscription    `json:"sonarr,omitempty"`
	FromManager       bool                           `json:"from_manager,omitempty" doc:"Originally staged from Sonarr."`
	FromApproval      bool                           `json:"from_approval,omitempty" doc:"Created automatically when a series or season request was approved."`
	AutoExtension     bool                           `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the video extension and retain the original as a backup. Requires upgrades. Missing-file recovery still requires approval."`
	AlternateClient   *acquisition.ProtocolClient    `json:"alternate_client,omitempty" doc:"Client for indexers using the other protocol. Required only when mixing torrents and Usenet."`
	AdditionalSources []acquisition.SourcePreference `json:"additional_sources,omitempty" maxItems:"11" doc:"Additional pinned indexers in tie-break order."`

	UseLinkedSeries     bool               `json:"use_linked_series,omitempty" doc:"Use the manually linked title-and-year series folder for episode imports. Requires a verified link and filenames without TMDB tags."`
	IndividualPositions bool               `json:"individual_positions,omitempty"`
	FutureRoute         *FutureRouteStatus `json:"future_route,omitempty"`
	StartAt             *SeriesStart       `json:"start_at,omitempty"`
	Paused              bool               `json:"paused,omitempty" doc:"New episode discovery is paused. Existing monitors remain independent."`
	FilenameTemplate    string             `json:"filename_template,omitempty" maxLength:"96" doc:"Optional filename stem for monitored imports. Start with {title}, optionally use {year} and {id}, and end TV names with {episode}."`
	AbsoluteGroup       string             `json:"absolute_group,omitempty" maxLength:"49" doc:"Reviewed TMDB order ID, optionally followed by a colon and sequence ID. The saved numbering must match."`
	AbsoluteStart       int                `json:"absolute_start,omitempty" minimum:"0" maximum:"9999" doc:"Release number for episode one, or the first reviewed position for a reordered season. Zero disables absolute matching."`
	Daily               bool               `json:"daily,omitempty" doc:"Match a single TV release by air date and explicit part when required."`
	SearchTitle         string             `json:"search_title,omitempty" maxLength:"150" doc:"Optional series name used by the indexer. Matches must include the same TMDB ID."`
	AllowDateOnly       bool               `json:"allow_date_only,omitempty" doc:"When TVmaze omits the airtime, wait until the verified air date has ended in every time zone."`
	TVMazeID            int                `json:"tvmaze_id,omitempty"`
	AirTime             *AirTime           `json:"air_time,omitempty"`
	SourceBinding       string             `json:"source_binding,omitempty"`
	ClientBinding       string             `json:"client_binding,omitempty"`
	PreferPacks         bool               `json:"prefer_packs,omitempty"`
	Upgrade             bool               `json:"upgrade,omitempty"`
	UpgradeScore        int                `json:"upgrade_score,omitempty"`
	AutoReplace         bool               `json:"auto_replace,omitempty"`
	FromSeason          int                `json:"from_season,omitempty" minimum:"1" maximum:"999" doc:"Start a series subscription at this regular season, inclusive. Omit for all regular seasons."`
	FollowSeries        bool               `json:"follow_series,omitempty"`
	Remaining           int                `json:"remaining,omitempty"`
	KnownCount          int                `json:"known_count,omitempty"`
	ID                  string             `json:"id" format:"uuid"`
	Revision            int                `json:"revision"`
	Title               string             `json:"title"`
	Season              int                `json:"season"`
	Quality             string             `json:"quality"`
	NextCheck           string             `json:"next_check" format:"date-time"`
	Problem             string             `json:"problem,omitempty"`
}
type Monitors struct {
	MovieFollowing []MovieFollow  `json:"movie_following,omitempty"`
	Tags           []string       `json:"tags,omitempty" maxItems:"128" doc:"Distinct tags on all monitors before filtering."`
	FileChecks     FileChecks     `json:"file_checks"`
	Feeds          []FeedStatus   `json:"feeds,omitempty"`
	MonitorCount   int            `json:"monitor_count" doc:"All monitors before filtering"`
	Following      []SeasonFollow `json:"following,omitempty"`
	Items          []Monitor      `json:"items" nullable:"false"`
	Total          int            `json:"total"`
}
type MonitorAction struct {
	FutureRoute *FutureRoute `json:"future_route,omitempty" doc:"Optional automatic quality route for new subscription additions only. Changing the mapping affects later additions."`
	Position    int          `json:"position,omitempty" minimum:"1" maximum:"20" doc:"One-based position in skipped for allow_release only. Bound to the reviewed monitor revision."`
	Action      string       `json:"action" enum:"pause,resume,retry,remove,unfollow,pause_follow,resume_follow,check_follow,route_future,clear_route,check_source,split_pack,replace,search,check_release,poll,restore,reacquire,reacquire_episode,space,allow_release,change_extension,auto_extension,review_extension,replace_stall,review_stall" doc:"Replace_stall permits one automatic skip on this individual download after two hours of unchanged active progress. Review_stall cancels the permission for the download, including all attached episodes for an approved pack. Auto_extension permits future verified upgrades to change the extension for one idle monitor. Review_extension restores manual review. Pause_follow and resume_follow control subscription discovery. Check_follow advances its next metadata check. All three keep existing monitors. Use route_future with future_route to route new subscription additions, or clear_route to resume the original settings. Check_source schedules an immediate refresh of a followed movie list or collection. Split_pack detaches one failed episode and starts an individual search. Space retries a held capacity check without duplicating an accepted transfer. Restore rechecks the original transfer for a missing import. Reacquire authorizes a new search and download for a checked missing video. Reacquire_episode detaches one checked missing episode from its confirmed pack and authorizes an individual search and download. Poll rechecks an unavailable client without resubmitting. Check_release advances a pending movie date check. Search advances the next check for a released monitor. Normal date, inventory and quality checks still apply."`
}
type MonitorWrite struct {
	MonitorAction
	Revision int `json:"revision"`
}
type MonitorResult struct {
	SubscriptionAdded bool `json:"subscription_added,omitempty"`
	Count             int  `json:"count"`
}

type AnnouncementRule struct {
	IncludeAny string `json:"include_any,omitempty" maxLength:"240" doc:"Match any comma-separated phrase. Leave blank for all remaining notices."`
	Input      string `json:"input,omitempty" enum:"feed,irc" doc:"Omit for both the indexer feed and the selected IRC channel."`
	Action     string `json:"action" enum:"search,notify,both,ignore"`
}

type AnnouncementPolicy struct {
	IRCChannel   string             `json:"irc_channel,omitempty" maxLength:"48" doc:"Configured channel alias. Leave blank to use only the indexer feed."`
	Rules        []AnnouncementRule `json:"rules,omitempty" maxItems:"8" doc:"First matching rule wins after common filters. No rules defaults to search. With rules, unmatched notices are ignored."`
	Paused       bool               `json:"paused,omitempty" doc:"Stop polling this source and media kind. Ordinary title searches continue."`
	RequireTMDB  bool               `json:"require_tmdb,omitempty" doc:"Only announcements with the matching TMDB identity can advance a search."`
	IncludeAny   string             `json:"include_any,omitempty" maxLength:"240" doc:"Comma-separated phrases. Require any one, ignoring case and punctuation."`
	ExcludeAny   string             `json:"exclude_any,omitempty" maxLength:"240" doc:"Ignore titles containing any of these comma-separated phrases."`
	DelayMinutes int                `json:"delay_minutes,omitempty" minimum:"0" maximum:"1440" doc:"Wait after an announcement before checking a title. Never postpones a scheduled search."`
}

type AnnouncementWrite struct {
	SourceBinding string             `json:"source_binding" pattern:"^[a-f0-9]{64}$"`
	Kind          string             `json:"kind" enum:"movie,series"`
	Revision      int                `json:"revision" minimum:"0"`
	Policy        AnnouncementPolicy `json:"policy"`
}

// FeedStatus is only returned to administrators. No feed URL or raw ID is public.
type AnnouncementChannel struct {
	ID     string `json:"id"`
	Status string `json:"status" enum:"connecting,connected,retrying,unavailable"`
}

type FeedStatus struct {
	Channels      []AnnouncementChannel `json:"channels,omitempty" doc:"Configured IRC aliases and live connection state. No server details or credentials."`
	Alerts        int                   `json:"alerts,omitempty" doc:"Monitor match alerts queued at the last feed check."`
	IRCCheckedAt  string                `json:"irc_checked_at,omitempty" format:"date-time"`
	IRCSearches   int                   `json:"irc_searches,omitempty"`
	IRCAlerts     int                   `json:"irc_alerts,omitempty"`
	IRCReleases   int                   `json:"irc_releases,omitempty"`
	IRCFiltered   int                   `json:"irc_filtered,omitempty"`
	SourceBinding string                `json:"source_binding,omitempty" doc:"Opaque source revision for editing this subscription."`
	Policy        AnnouncementPolicy    `json:"policy"`
	Revision      int                   `json:"revision"`
	Filtered      int                   `json:"filtered" doc:"New announcements excluded by this subscription at the last check."`
	ResumePage    int                   `json:"resume_page,omitempty" minimum:"0" maximum:"100" doc:"Next page of an unfinished feed backfill, counting from one."`
	Pages         int                   `json:"pages,omitempty" minimum:"0" maximum:"20" doc:"Pages read during the last successful check."`
	PageLimit     int                   `json:"page_limit,omitempty" minimum:"0" maximum:"20" doc:"Configured maximum pages per check."`
	Source        string                `json:"source"`
	Kind          string                `json:"kind" enum:"movie,series"`
	CheckedAt     string                `json:"checked_at" format:"date-time"`
	NextCheck     string                `json:"next_check" format:"date-time"`
	NewReleases   int                   `json:"new_releases"`
	Searches      int                   `json:"searches"`
	Problem       string                `json:"problem,omitempty"`
}

type FileReport struct {
	StreamCheck     bool `json:"stream_check,omitempty" doc:"This run included stream inspection."`
	RequestProblems int  `json:"request_problems,omitempty" doc:"Approved movie requests with file or stream problems."`

	LibrarySearches     int `json:"library_searches,omitempty"`
	LibrarySkipped      int `json:"library_skipped,omitempty"`
	ReplacementSearches int `json:"replacement_searches,omitempty" doc:"New Deluge replacement searches started for missing imports."`
	ReplacementSkipped  int `json:"replacement_skipped,omitempty" doc:"Missing downloads left for review or a later check."`
	RestoresQueued      int `json:"restores_queued,omitempty" doc:"Missing videos queued for transfer verification and restoration. Completion is reported on the individual job."`
	RequestMovies       int `json:"request_movies,omitempty" doc:"Approved movie requests included in the check totals."`
	VideoConversions    int `json:"video_conversions,omitempty" doc:"Files with known video codecs other than H.264."`
	AudioConversions    int `json:"audio_conversions,omitempty" doc:"Files with at least one non-AAC audio track."`
	SubtitleLoss        int `json:"subtitle_loss,omitempty" doc:"Files with embedded subtitles excluded from MKV conversions."`
	StreamsOK           int `json:"streams_ok,omitempty"`
	StreamsSilent       int `json:"streams_silent,omitempty" doc:"No recognized audio stream."`
	StreamsUnknown      int `json:"streams_unknown,omitempty" doc:"Unsupported format or inspection failed."`
	StreamsDeferred     int `json:"streams_deferred,omitempty"`
	Verified            int `json:"verified"`
	Missing             int `json:"missing"`
	Changed             int `json:"changed"`
	Unavailable         int `json:"unavailable"`
	Untracked           int `json:"untracked" doc:"Older imports without file identity evidence"`
	Skipped             int `json:"skipped" doc:"Jobs changed during the check"`
}

type PackReplacement struct {
	OnStall bool   `json:"on_stall,omitempty" doc:"Authorize one replacement of this active download only after two hours of unchanged progress on all waiting episodes. Omit for immediate recovery of a failed pack."`
	Review  string `json:"review" pattern:"^[a-f0-9]{64}$" doc:"Snapshot of the reviewed pack and its episode revisions."`
}
type PackReplacementWrite struct {
	PackReplacement
	Revision int `json:"revision"`
}
type PackReplacementReview struct {
	Waiting      []string `json:"waiting,omitempty" doc:"Episodes on the confirmed download included in a stall review."`
	FailedLabels []string `json:"failed_labels,omitempty" doc:"Season-qualified failures for a multi-season pack."`
	KeptLabels   []string `json:"kept_labels,omitempty" doc:"Season-qualified retained episodes for a multi-season pack."`
	PackReplacementWrite
	Release string `json:"release,omitempty"`
	Failed  []int  `json:"failed" nullable:"false"`
	Kept    []int  `json:"kept" nullable:"false"`
}

// PackOptions lists aired episodes without any overlapping monitor. Actual
// file availability and library ownership are rechecked before each import.
type PackOptions struct {
	Season   int       `json:"season" doc:"Season of the returned episode choices."`
	Revision int       `json:"revision"`
	Episodes []Episode `json:"episodes" nullable:"false"`
}
type PackSelection struct {
	AdditionalSeasons []PackSeason `json:"additional_seasons,omitempty" maxItems:"9" doc:"Further seasons from this transfer, in increasing order after season. Up to 250 episodes total. All selections are checked together."`
	Season            int          `json:"season,omitempty" minimum:"1" maximum:"999" doc:"Season containing the selected episodes. Defaults to the original monitor's season."`
	Episodes          []int        `json:"episodes" minItems:"1" maxItems:"250" uniqueItems:"true"`
}
type PackWrite struct {
	PackSelection
	Revision int `json:"revision"`
}
