package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type ApprovalUpgrades struct {
	Upgrade       bool `json:"upgrade,omitempty" doc:"Track verified original imports in Wanted until the preferred quality and score are reached."`
	UpgradeScore  int  `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000" doc:"Zero targets the quality cutoff alone."`
	AutoExtension bool `json:"auto_extension,omitempty" doc:"Allow verified upgrades to change the file extension and retain the original as a backup."`
}

type SeriesAutomationConfig struct {
	ApprovalUpgrades
	Enabled     bool                   `json:"is_enabled"`
	Rule        *acquisition.MovieRule `json:"rule,omitempty"`
	PreferPacks bool                   `json:"prefer_packs,omitempty" doc:"Try a single complete season download for missing episodes in fully aired regular seasons."`
	AutoReplace bool                   `json:"auto_replace,omitempty" doc:"Try up to two alternate releases after confirmed download failures."`
}

type SeriesAutomation struct {
	SeriesAutomationConfig
	Revision int `json:"revision" minimum:"0"`
}

type MovieAutomation struct {
	ApprovalUpgrades
	MovieWindow *MovieWindow           `json:"movie_window,omitempty" doc:"Wait for a confirmed regional release before automatic searches and submission."`
	Processing  *ImportConfig          `json:"processing,omitempty" doc:"Processing and filename settings for approved movies. Omit for original quality with the default name."`
	Revision    int                    `json:"revision" minimum:"0"`
	Rule        *acquisition.MovieRule `json:"rule,omitempty"`
}
type MovieAutomationSettings struct {
	MovieAutomation
	Endpoints          acquisition.MovieEndpoints `json:"endpoints"`
	HardlinkImports    bool                       `json:"hardlink_imports,omitempty"`
	CanImport          bool                       `json:"can_import"`
	EndpointsAvailable bool                       `json:"endpoints_available"`
}
type MovieAutomationConfig struct {
	ApprovalUpgrades
	KeepWaitingImports bool                   `json:"keep_waiting_imports,omitempty" doc:"For this rule edit only, finish already submitted automatic imports with their original settings. Both rules must enable library imports."`
	MovieWindow        *MovieWindow           `json:"movie_window,omitempty" doc:"Wait for a confirmed regional release before automatic searches and submission."`
	Processing         *ImportConfig          `json:"processing,omitempty" doc:"Processing and filename settings for approved movies. Omit for original quality with the default name."`
	Enabled            bool                   `json:"is_enabled"`
	Rule               *acquisition.MovieRule `json:"rule,omitempty"`
}
type MovieAutomationWrite struct {
	MovieAutomationConfig
	Revision int `json:"revision"`
}
type StartSearch struct {
	RecheckRelease bool `json:"recheck_release,omitempty" doc:"Advance a pending regional release check without replacing the job or changing the rule."`
	RuleRevision   int  `json:"rule_revision" minimum:"1"`
}
type StartSearchWrite struct {
	StartSearch
	Revision int `json:"revision"`
}
type MoviePreviewInput struct {
	MovieWindow *MovieWindow          `json:"movie_window,omitempty" doc:"Wait for a confirmed regional release before the first automatic search."`
	TMDBID      int                   `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Rule        acquisition.MovieRule `json:"rule"`
}
type MoviePreview struct {
	PendingWaitMinutes int `json:"pending_wait_minutes,omitempty" doc:"Earliest matching fallback window in minutes from first discovery."`
	UnavailableSources int `json:"unavailable_sources,omitempty" doc:"Selected indexers that could not complete this search."`

	PagesRead     int                            `json:"pages_read,omitempty" doc:"Successful indexer pages read across all searches."`
	SearchLimited bool                           `json:"search_limited,omitempty" doc:"At least one query stopped because of the page limit or a non-advancing source."`
	RetryAt       string                         `json:"retry_at,omitempty" format:"date-time" doc:"Earliest time a delayed release can qualify."`
	Alternatives  []acquisition.MovieCandidate   `json:"alternatives,omitempty" doc:"Next three eligible candidates in preference order"`
	Skipped       []acquisition.ReleaseRejection `json:"skipped,omitempty" doc:"First failed check for each rejected result across the source pages"`
	Count         int                            `json:"count"`
	Best          *acquisition.MovieCandidate    `json:"best,omitempty"`
}
