package contract

// File identifiers refer to a specific local file generation. Filesystem
// paths, media server credentials and other viewers' activity stay private.
type PlaybackTrack struct {
	MoviePart  int               `json:"movie_part,omitempty" doc:"Number on a split movie file."`
	MovieParts int               `json:"movie_parts,omitempty" doc:"Number of files in a contiguous, unambiguous movie set."`
	NextPartID string            `json:"next_part_id,omitempty" doc:"Next local video in the same verified movie set."`
	Edition    string            `json:"edition,omitempty" doc:"Recognized movie edition from the local filename."`
	ID         string            `json:"id"`
	Season     int               `json:"season,omitempty"`
	EpisodeEnd int               `json:"episode_end,omitempty" doc:"Inclusive last episode for a combined video"`
	Episode    int               `json:"episode,omitempty"`
	Container  string            `json:"container"`
	Bytes      int64             `json:"bytes"`
	Progress   *PlaybackProgress `json:"progress,omitempty"`
}
type PlaybackList struct {
	Tracks []PlaybackTrack `json:"tracks" nullable:"false"`
}
type SubtitleUpload struct {
	MissingKind string `json:"missing_kind,omitempty" enum:"full,accessible,forced" doc:"For episode batches, create only if this language and track requirement is still unmet. Cannot replace an existing track."`
	ReplaceID   string `json:"replace_id,omitempty" pattern:"^[0-9a-f]{64}$" doc:"Replace this exact Cask import only if it still occupies the same video, language and variant"`
	Language    string `json:"language" pattern:"^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$" doc:"Lowercase language tag, or und if unknown"`
	Variant     string `json:"variant,omitempty" enum:"forced,sdh,cc"`
	Text        string `json:"text" minLength:"1" maxLength:"524288" doc:"UTF-8 SRT or WebVTT text, at most 512 KiB"`
}

type SubtitleRemoval struct {
	Removed bool `json:"removed"`
}

type PlaybackSubtitle struct {
	ReleaseTagged bool   `json:"release_tagged,omitempty" doc:"External track matched by a unique technical release suffix. Timing may differ from this video."`
	Imported      bool   `json:"imported,omitempty" doc:"A shared, Cask-managed track stored outside the media directory"`
	Embedded      bool   `json:"embedded,omitempty" doc:"Text stream extracted on demand from this video"`
	ID            string `json:"id"`
	Language      string `json:"language"`
	Variant       string `json:"variant,omitempty"`
	Format        string `json:"format"`
}
type SubtitleFile struct {
	VTT string `json:"vtt"`
}
type PlaybackAudioTrack struct {
	Number      int    `json:"number" minimum:"1" maximum:"32" doc:"One-based audio track number in this specific video."`
	Language    string `json:"language" doc:"Lowercase language tag or und for unknown."`
	Codec       string `json:"codec"`
	Channels    int    `json:"channels,omitempty"`
	Default     bool   `json:"default,omitempty"`
	Commentary  bool   `json:"commentary,omitempty"`
	Descriptive bool   `json:"descriptive,omitempty"`
}

type PlaybackFormat struct {
	AudioTracks            []PlaybackAudioTrack `json:"audio_tracks,omitempty" maxItems:"32" doc:"Audio tracks available for server conversion, in file order."`
	DurationSeconds        float64              `json:"duration_seconds,omitempty" doc:"Probed runtime when known, in seconds."`
	SegmentSeconds         int                  `json:"segment_seconds,omitempty" doc:"Length of an on-demand H.264 MP4 segment. Omitted when server conversion is unavailable."`
	SubtitleScanIncomplete bool                 `json:"subtitle_scan_incomplete,omitempty" doc:"Known tracks can be used, but a scan limit or read failure prevents confirming missing subtitles."`
	SubtitleSearch         bool                 `json:"subtitle_search,omitempty" doc:"An administrator may search for subtitles for this linked file. Download access is checked separately."`
	Subtitles              []PlaybackSubtitle   `json:"subtitles,omitempty"`
	Video                  string               `json:"video"`
	Audio                  string               `json:"audio,omitempty"`
	MIME                   string               `json:"mime"`
}
type PlaybackPosition struct {
	Seconds   float64 `json:"seconds" minimum:"0" maximum:"604800"`
	Duration  float64 `json:"duration" exclusiveMinimum:"0" maximum:"604800"`
	Completed bool    `json:"completed"`
}
type PlaybackProgress struct {
	PlaybackPosition
	UpdatedAt string `json:"updated_at" format:"date-time"`
	Revision  int64  `json:"revision"`
}
type PlaybackWrite struct {
	PlaybackPosition
	Revision int64 `json:"revision" minimum:"0" doc:"Use the last saved revision or zero for a new file."`
}

type SubtitleVideo struct {
	Title      string        `json:"title"`
	Year       int           `json:"year,omitempty"`
	Searchable bool          `json:"searchable"`
	Track      PlaybackTrack `json:"track"`
}
type SubtitleInventory struct {
	Videos     []SubtitleVideo `json:"videos" nullable:"false"`
	Total      int             `json:"total"`
	Configured bool            `json:"configured"`
}
type SubtitleDownload struct {
	Language  string `json:"language" pattern:"^[a-z]{2,3}(-[a-z0-9]{2,8}){0,2}$"`
	Kind      string `json:"kind" enum:"full,forced,accessible"`
	Selection string `json:"selection" pattern:"^[a-f0-9]{64}$" doc:"Reviewed single-file release for this video and filter"`
}
type SubtitleCandidate struct {
	MatchScore   int      `json:"match_score" doc:"Local release label match points. This does not verify subtitle timing."`
	MatchReasons []string `json:"match_reasons,omitempty" doc:"Signals used to rank this subtitle."`
	Selection    string   `json:"selection,omitempty"`
	FileID       int      `json:"-"`
	Release      string   `json:"release"`
	URL          string   `json:"url"`
	Downloads    int      `json:"downloads"`
	Accessible   bool     `json:"accessible"`
	Forced       bool     `json:"forced"`
}
type SubtitleSearch struct {
	ScheduleKey      string              `json:"schedule_key,omitempty" doc:"Binds a scheduled exact search to this file, linked title and subtitle requirement."`
	DownloadsEnabled bool                `json:"downloads_enabled,omitempty"`
	Results          []SubtitleCandidate `json:"results" nullable:"false"`
}

type LibrarySubtitleRule struct {
	Language string `json:"language" enum:"en,es,fr,de,pt,pt-br,it,nl,sv,da,no,fi,pl,uk,ru,tr,ar,he,hi,ja,ko,zh,zh-hans,zh-hant"`
	Kind     string `json:"kind" enum:"full,accessible,forced"`
}

type SubtitleAutomationConfig struct {
	Upgrade    bool                  `json:"upgrade,omitempty" doc:"Replace a non-exact provider download only with a unique exact release match of the same language and variant."`
	AutoSync   bool                  `json:"auto_sync,omitempty" doc:"Estimate a constant timing correction from local audio on new library rule downloads. Keep original timing when uncertain."`
	Revision   int                   `json:"revision" minimum:"0" doc:"Revision from the most recent settings read."`
	Enabled    bool                  `json:"enabled" doc:"Allow recurring exact-match searches and downloads for current and future local videos."`
	Scope      string                `json:"scope" enum:"movies,series,both"`
	DailyLimit int                   `json:"daily_limit" minimum:"1" maximum:"100" doc:"Maximum automatic searches per UTC day, each allowing at most one download."`
	Rules      []LibrarySubtitleRule `json:"rules" minItems:"1" maxItems:"5" uniqueItems:"true" nullable:"false"`
}

type SubtitleAutomationResult struct {
	LibrarySubtitleRule
	Title   string `json:"title"`
	Checked string `json:"checked" format:"date-time"`
	Status  string `json:"status" enum:"searching,missing,unavailable,review,imported,covered"`
	Message string `json:"message"`
}

type SubtitleAutomation struct {
	SubtitleAutomationConfig
	Available bool                       `json:"available" doc:"Provider downloads enabled on this server."`
	Used      int                        `json:"used" minimum:"0"`
	Next      string                     `json:"next,omitempty" format:"date-time"`
	Message   string                     `json:"message"`
	Recent    []SubtitleAutomationResult `json:"recent" maxItems:"30" nullable:"false"`
}

type SubtitlePlan struct {
	Video       string `json:"video" pattern:"^[a-f0-9]{64}$"`
	Language    string `json:"language" enum:"en,es,fr,de,pt,pt-br,it,nl,sv,da,no,fi,pl,uk,ru,tr,ar,he,hi,ja,ko,zh,zh-hans,zh-hant"`
	Kind        string `json:"kind" enum:"full,accessible,forced"`
	ScheduleKey string `json:"schedule_key" pattern:"^[a-f0-9]{64}$"`
}

type SubtitleJob struct {
	SubtitlePlan
	ID      string `json:"id" format:"uuid"`
	Title   string `json:"title"`
	Status  string `json:"status" enum:"pending,covered,imported,review,cancelled,expired"`
	Message string `json:"message"`
	Checks  int    `json:"checks"`
	Next    string `json:"next,omitempty" format:"date-time"`
	Expires string `json:"expires" format:"date-time"`
}

type SubtitleJobs struct {
	Enabled bool          `json:"enabled"`
	Items   []SubtitleJob `json:"items" nullable:"false" maxItems:"256"`
}
