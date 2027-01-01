package contract

import catalog "github.com/flagon-io/cask/services/catalog/contract"

type FulfillmentRouteConfig struct {
	Enabled bool                      `json:"is_enabled"`
	Target  *catalog.DelegationTarget `json:"target,omitempty"`
}
type FulfillmentRoute struct {
	FulfillmentRouteConfig
	Kind     string `json:"kind" enum:"movie,series"`
	Revision int    `json:"revision" minimum:"0"`
}
type FulfillmentRoutes struct {
	SeriesRuleRevision int                `json:"series_rule_revision,omitempty"`
	MovieRuleRevision  int                `json:"movie_rule_revision,omitempty"`
	Routes             []FulfillmentRoute `json:"routes"`
}
type FulfillmentRouteWrite struct {
	FulfillmentRouteConfig
	Revision int `json:"revision"`
}
type ImportConfig struct {
	FilenameTemplate string `json:"filename_template,omitempty" maxLength:"96" doc:"Movie filename template pinned to this import. Empty uses the default."`
	KeepSubtitles    bool   `json:"keep_subtitles,omitempty"`
	MaxOutputGiB     int    `json:"max_output_gib,omitempty" minimum:"0" maximum:"1048576" doc:"Maximum total MKV output size for the movie in GiB. Zero disables the limit."`
	Mode             string `json:"mode" enum:"copy,transcode,selective" doc:"Selective converts only non-H.264 video and non-AAC audio when creating an MKV."`
}
type ImportAction struct {
	ImportConfig
	Revision int `json:"revision"`
}
type FulfillmentAction struct {
	Revision int `json:"revision"`
}

type TorrentVideoOption struct {
	Parts []string `json:"parts,omitempty" doc:"Ordered filenames for a split movie. One selection imports the complete set."`
	Key   string   `json:"key" pattern:"^[a-f0-9]{64}$"`
	Name  string   `json:"name"`
	Size  int64    `json:"size" minimum:"1"`
}

type TorrentVideoReview struct {
	Conversion *ImportConfig        `json:"conversion,omitempty" doc:"Saved conversion settings for all parts of a split movie."`
	Videos     []TorrentVideoOption `json:"videos" minItems:"1" maxItems:"50"`
}

type TorrentVideoChoice struct {
	Key string `json:"key" pattern:"^[a-f0-9]{64}$"`
}

type TorrentVideoWrite struct {
	Revision int `json:"revision"`
	TorrentVideoChoice
}

// FileInspections contains only the latest checks for a completed import.
// File paths and download receipts remain private to Discovery.
type FileInspections struct {
	Files []VideoInspection `json:"files" minItems:"1" maxItems:"12" nullable:"false"`
}

type VideoInspection struct {
	Disc        int         `json:"disc,omitempty" minimum:"1" maximum:"12"`
	Health      string      `json:"health" enum:"verified,missing,changed,unavailable"`
	StreamState string      `json:"stream_state,omitempty" enum:"ok,no_audio,unknown"`
	Checked     string      `json:"checked,omitempty" format:"date-time" doc:"Last inspection of the streams in this verified file."`
	Review      CodecReview `json:"review"`
}

// Fulfillment is independent of request approval and never asserts playback.
type Fulfillment struct {
	PreviewID   string           `json:"preview_id,omitempty" doc:"Reference to a confirmed engine transfer. Preview requires playback permission and verified pieces."`
	Inspections *FileInspections `json:"inspections,omitempty" doc:"Administrator-only file and stream results for movie requests and monitored discs."`

	CanChooseVideo   bool     `json:"can_choose_video,omitempty" doc:"An administrator may review competing videos from the confirmed torrent."`
	TransferID       string   `json:"transfer_id,omitempty" doc:"Administrator-only Activity reference for a confirmed torrent."`
	CanCheckFile     bool     `json:"can_check_file,omitempty" doc:"File identity recorded for administrator review."`
	CanFollowTorrent bool     `json:"can_follow_torrent,omitempty" doc:"An administrator may check for the exact unconfirmed torrent on the original client and approve tracking it without another submission."`
	FilenameTemplate string   `json:"filename_template,omitempty" maxLength:"96" doc:"Movie filename template pinned to this import. Empty uses the default."`
	ReleaseHold      bool     `json:"release_hold,omitempty" doc:"Waiting for movie release confirmation."`
	SpaceHold        bool     `json:"space_hold,omitempty" doc:"Waiting for the configured storage reserve before submission or import"`
	TransferChecks   int      `json:"transfer_checks_failed,omitempty" doc:"Consecutive unavailable reads, capped at eight for backoff"`
	NextPoll         string   `json:"next_poll,omitempty" format:"date-time"`
	Progress         *float64 `json:"progress,omitempty" minimum:"0" maximum:"1"`
	NextSearchAt     string   `json:"next_search_at,omitempty" format:"date-time"`
	HardlinkImports  bool     `json:"hardlink_imports,omitempty"`
	MovieParts       int      `json:"movie_parts,omitempty" doc:"Number of discs with recorded destinations for repair."`
	CanImport        bool     `json:"can_import,omitempty"`
	Native           bool     `json:"is_native,omitempty"`
	ID               string   `json:"id"`
	Status           string   `json:"status" enum:"available,monitoring,waiting,importing,imported,import_failed,submitted,queued,dispatching,retrying,reconciling,delegated,already_managed,blocked,needs_review,cancelled"`
	Revision         int      `json:"revision"`
	Attempts         int      `json:"attempts"`
	Message          string   `json:"message"`
	UpdatedAt        string   `json:"updated_at" format:"date-time"`
}

type MovieFolderApproval struct {
	Token string `json:"token" pattern:"^[a-f0-9]{64}$" doc:"Opaque review token for this storage location and folder state."`
}

type MovieFolderWrite struct {
	MovieFolderApproval
	Revision int `json:"revision"`
}

type RequestFile struct {
	FolderAction     string       `json:"folder_action,omitempty" enum:"create,use_empty" doc:"A separate review can recreate or accept an empty directory at the recorded title location."`
	FolderToken      string       `json:"folder_token,omitempty" doc:"Submit only after reviewing the folder action. Does not authorize a download or import."`
	LibraryExtension string       `json:"library_extension,omitempty" enum:"mkv,mp4,m4v,webm" doc:"Recorded library video extension."`
	ExtensionChange  string       `json:"extension_change,omitempty" enum:"mkv,mp4,m4v,webm" doc:"A verified replacement needs administrator approval to publish this extension for this transfer only."`
	Revision         int          `json:"revision"`
	Library          string       `json:"library" enum:"verified,missing,changed,unavailable"`
	Download         string       `json:"download" enum:"verified,missing,changed,unavailable"`
	Processing       ImportConfig `json:"processing"`
	CanReacquire     bool         `json:"can_reacquire" doc:"The original video and transfer are missing. An administrator can select a replacement using the recorded processing settings."`
	CanRetry         bool         `json:"can_retry" doc:"Retry the already submitted replacement with its saved import settings."`
	CanRestore       bool         `json:"can_restore" doc:"The original download matches and the recorded destination is vacant. The worker rechecks the client and library before publication."`
}

type MoviePartReview struct {
	Parts   []MoviePartState `json:"parts"`
	Message string           `json:"message,omitempty"`
}
type MoviePartState struct {
	Number     int    `json:"number"`
	Library    string `json:"library" enum:"verified,missing,changed,unavailable"`
	Download   string `json:"download" enum:"verified,missing,changed,unavailable"`
	CanRestore bool   `json:"can_restore"`
}
type MoviePartChoice struct {
	AdditionalNumbers []int `json:"additional_numbers,omitempty" maxItems:"11" doc:"Additional missing disc numbers to restore with number. Each selected disc must be unique. Restores run in disc order."`
	Number            int   `json:"number" minimum:"1" maximum:"12"`
}
type MoviePartWrite struct {
	Revision int `json:"revision"`
	MoviePartChoice
}
