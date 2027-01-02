package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type EmbeddedTrack struct {
	Commentary bool   `json:"commentary,omitempty" doc:"Audio marked as commentary by a disposition flag or recognized track label."`
	Kind       string `json:"kind" enum:"audio,subtitle"`
	Codec      string `json:"codec"`
	Language   string `json:"language,omitempty" doc:"Reported language tag, when known"`
	Channels   int    `json:"channels,omitempty"`
	Default    bool   `json:"default,omitempty"`
	Forced     bool   `json:"forced,omitempty"`
}

type FileVersion struct {
	AudioLanguages    []string        `json:"audio_languages,omitempty" maxItems:"64" doc:"Recognized audio languages for review, excluding commentary and subtitles."`
	OriginalLanguage  string          `json:"original_language,omitempty" doc:"Title language from the metadata provider for score review."`
	SourceLabel       string          `json:"source_label,omitempty" doc:"Recognized filename source for review, or ambiguous if the labels conflict. This is not a stream measurement."`
	QualityTier       int             `json:"quality_tier,omitempty" doc:"One-based quality group under this monitor's fixed rule."`
	ReplacementStem   string          `json:"replacement_stem,omitempty" doc:"Reviewed basename without the extension for upgrades that remove old release tags."`
	Pinned            bool            `json:"pinned,omitempty" doc:"Explicitly excluded from automatic removal and Trash until unpinned."`
	ProtectedOriginal bool            `json:"protected_original,omitempty" doc:"Adopted or legacy version excluded from automatic backup removal."`
	CanRecover        bool            `json:"can_recover,omitempty" doc:"This verified backup can become the active video at a vacant path."`
	Trashed           bool            `json:"trashed,omitempty" doc:"Set aside without removing the file. Restore before switching."`
	Purging           bool            `json:"purging,omitempty" doc:"Removal interrupted. Review and confirm again to finish."`
	CanPurge          bool            `json:"can_purge,omitempty" doc:"A separate verified backup is available."`
	LooseMovie        bool            `json:"loose_movie,omitempty" doc:"The reviewed movie is directly under the movies root and will remain there."`
	LinkedMovie       bool            `json:"linked_movie,omitempty" doc:"The reviewed movie match must stay linked through each exchange."`
	LinkedSeries      bool            `json:"linked_series,omitempty" doc:"This file is in a manually linked series folder. Continued upgrades require that match."`
	Filename          string          `json:"filename,omitempty" doc:"Verified library basename shown during local ownership review."`
	DetectedTemplate  string          `json:"detected_template,omitempty" doc:"Filename template that the monitor will retain after adoption."`
	CompatibleCopy    bool            `json:"compatible_copy,omitempty"`
	VideoCodec        string          `json:"video_codec,omitempty"`
	Tracks            []EmbeddedTrack `json:"tracks,omitempty" doc:"Embedded audio and subtitle streams from the local file inspection"`
	ID                string          `json:"id" doc:"Opaque version identifier bound to this monitor"`
	Quality           string          `json:"quality"`
	Bytes             int64           `json:"bytes"`
	Score             int             `json:"score"`
	Width             int             `json:"width,omitempty"`
	Height            int             `json:"height,omitempty"`
	Format            string          `json:"format"`
	Archived          string          `json:"archived,omitempty" format:"date-time"`
	Verified          bool            `json:"verified" doc:"Recorded file identity still matches"`
}

// CodecReview describes selective MKV output without starting a conversion.
type CodecReview struct {
	VideoCodec    string `json:"video_codec"`
	EncodeVideo   bool   `json:"encode_video"`
	EncodeAudio   int    `json:"encode_audio"`
	CopyAudio     int    `json:"copy_audio"`
	DropSubtitles int    `json:"drop_subtitles"`
}

type ImportStreams struct {
	Review          CodecReview `json:"review"`
	Revision        int         `json:"revision"`
	File            FileVersion `json:"file"`
	RecognizedAudio bool        `json:"recognized_audio"`
}

type FileVersions struct {
	KeepBackups int           `json:"keep_backups,omitempty" minimum:"0" maximum:"19" doc:"Number of previous upgrades to retain. Zero means manual cleanup."`
	CanRotate   bool          `json:"can_rotate,omitempty" doc:"This monitor can enable automatic removal of the oldest eligible verified backup after a successful upgrade."`
	Missing     bool          `json:"missing,omitempty" doc:"The active video is missing. A verified backup can be promoted without replacing another file."`
	CanStage    bool          `json:"can_stage,omitempty"`
	Revision    int           `json:"revision"`
	Active      FileVersion   `json:"active"`
	Backups     []FileVersion `json:"backups" nullable:"false"`
	Adoption    bool          `json:"adoption"`
}
type ScoreBaseline struct {
	Suffix string `json:"suffix" minLength:"1" maxLength:"512" doc:"Administrator-confirmed labels of the current release, including its measured resolution."`
	Score  int    `json:"score" doc:"Score previewed with the selected rule. Recalculated before adoption."`
}
type VersionAction struct {
	Baseline         *ScoreBaseline         `json:"baseline,omitempty" doc:"Required only for score upgrades at the verified resolution."`
	InstalledSource  string                 `json:"installed_source,omitempty" enum:"HDTV,WEBDL,WEBRip,Bluray,Remux" doc:"Confirm the original source when adopting with a source order."`
	ImportRule       *acquisition.MovieRule `json:"import_rule,omitempty" doc:"Required only to start automatic upgrades on a one-time Deluge import. Use the reviewed resolution target or source order."`
	ReplacementStem  string                 `json:"replacement_stem,omitempty" maxLength:"220" doc:"For adoption, confirm the exact reviewed filename without the extension or old release tags. Omit for an unchanged stem."`
	UpgradeScore     int                    `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000" doc:"Keep searching until the cutoff and this score are reached. A positive target is required with score."`
	KeepBackups      int                    `json:"keep_backups,omitempty" minimum:"0" maximum:"19" doc:"Retention only. Use active as the version ID. Zero disables automatic removal. Enabling requires explicit confirmation and a limit at least as high as the current backup count."`
	ConfirmRotation  bool                   `json:"confirm_rotation,omitempty" doc:"Authorize permanent removal of the oldest eligible backup after future upgrades."`
	ConfirmRemoval   bool                   `json:"confirm_removal,omitempty" doc:"Required only for permanent removal of a previously trashed backup."`
	MaxSourcePercent int                    `json:"max_source_percent,omitempty" minimum:"0" maximum:"200" doc:"Compatible copies only. Output byte limit as a percentage of the verified original. Zero disables this limit."`
	Action           string                 `json:"action" enum:"adopt,switch,stage,trash,restore,purge,recover,retention,pin,unpin"`
	VersionID        string                 `json:"version_id" minLength:"1" maxLength:"64"`
	Target           string                 `json:"target,omitempty" enum:"720p,1080p,2160p,2160p_via_1080p,score,source_order" doc:"Choose a higher resolution, a preferred source group or a better score at the current resolution."`
}
type VersionWrite struct {
	VersionAction
	Revision int `json:"revision"`
}

type UpgradeReview struct {
	Targets []MonitorTarget `json:"targets" minItems:"1" maxItems:"12" nullable:"false" doc:"Local movie or episode monitors with library imports enabled."`
}
type UpgradeCandidate struct {
	MonitorTarget
	File    *FileVersion `json:"file,omitempty"`
	Problem string       `json:"problem,omitempty" doc:"A skipped file cannot be selected for upgrades."`
}
type UpgradeReport struct {
	Items []UpgradeCandidate `json:"items" nullable:"false"`
}
type UpgradeChoice struct {
	Baseline        *ScoreBaseline `json:"baseline,omitempty" doc:"Required only for score upgrades at the verified resolution."`
	InstalledSource string         `json:"installed_source,omitempty" enum:"HDTV,WEBDL,WEBRip,Bluray,Remux" doc:"Confirm the original source when adopting with a source order."`
	ReplacementStem string         `json:"replacement_stem,omitempty" maxLength:"220" doc:"For adoption, confirm the exact reviewed filename without the extension or old release tags. Omit for an unchanged stem."`
	UpgradeScore    int            `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000" doc:"Keep searching until the cutoff and this score are reached. A positive target is required with score."`
	MonitorTarget
	VersionID string `json:"version_id" pattern:"^[a-f0-9]{64}$" doc:"Verified file ID from the upgrade review."`
	Target    string `json:"target" enum:"720p,1080p,2160p,2160p_via_1080p,score,source_order" doc:"Choose a higher resolution, a preferred source group or a better score at the current resolution."`
}
type UpgradeBatch struct {
	ImportRule *acquisition.MovieRule `json:"import_rule,omitempty" doc:"Required if the selection includes one-time Deluge imports. Only those entries get this source, client and release policy."`
	Targets    []UpgradeChoice        `json:"targets" minItems:"1" maxItems:"12" nullable:"false" doc:"Only reviewed files explicitly approved for automatic replacement. One stale selection rejects the batch."`
}
