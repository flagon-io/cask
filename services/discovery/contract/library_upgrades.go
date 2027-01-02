package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

// LibraryMovie retains the original movie request shape. A track and
// episode number select a numbered series video in the same inventory.
type LibraryMovie struct {
	Season       int    `json:"season,omitempty" minimum:"0" maximum:"999"`
	Episode      int    `json:"episode,omitempty" minimum:"1" maximum:"9999"`
	EpisodeEnd   int    `json:"episode_end,omitempty" minimum:"2" maximum:"9999" doc:"Inclusive last episode in a combined file of up to eight consecutive episodes."`
	TrackID      string `json:"track_id,omitempty" pattern:"^[a-f0-9]{64}$" doc:"Required for episodes. Select an exact local video from the title's playback list."`
	ItemID       string `json:"item_id" pattern:"^cask:library:[a-f0-9]{64}$"`
	TMDBID       int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	MovieEdition string `json:"movie_edition,omitempty" maxLength:"40"`
}
type LibraryUpgradeReview struct {
	Targets []LibraryMovie `json:"targets" minItems:"1" maxItems:"12" nullable:"false"`
}
type LibraryUpgradeCandidate struct {
	LibraryMovie
	Title   string       `json:"title"`
	Year    string       `json:"year"`
	File    *FileVersion `json:"file,omitempty"`
	Problem string       `json:"problem,omitempty"`
}
type LibraryUpgradeReport struct {
	Items []LibraryUpgradeCandidate `json:"items" nullable:"false"`
}
type LibraryUpgradeChoice struct {
	Baseline        *ScoreBaseline `json:"baseline,omitempty" doc:"Required only for score upgrades at the verified resolution."`
	InstalledSource string         `json:"installed_source,omitempty" enum:"HDTV,WEBDL,WEBRip,Bluray,Remux" doc:"Required with source_order. Administrator-confirmed origin of the current video, checked against any recognized filename label."`
	ReplacementStem string         `json:"replacement_stem,omitempty" maxLength:"220" doc:"For adoption, confirm the exact reviewed filename without the extension or old release tags. Omit for an unchanged stem."`
	UpgradeScore    int            `json:"upgrade_score,omitempty" minimum:"0" maximum:"750000" doc:"Keep searching until the cutoff and this score are reached. A positive target is required with score."`
	LibraryMovie
	VersionID string `json:"version_id" pattern:"^[a-f0-9]{64}$"`
	Target    string `json:"target" enum:"720p,1080p,2160p,2160p_via_1080p,score,source_order,recover" doc:"Use score with reviewed labels at the current resolution. Use recover to watch for loss at the verified resolution with Deluge. Use source_order with a preferred source order and a confirmed current source. The intermediate 1080p option requires a 720p file."`
}
type LibraryUpgradeBatch struct {
	Targets []LibraryUpgradeChoice `json:"targets" minItems:"1" maxItems:"12" nullable:"false"`
	Rule    acquisition.MovieRule  `json:"rule" doc:"Shared source, client and filters. Apply the shared source order or choose upgrades or recovery per video."`
	Confirm bool                   `json:"confirm" doc:"Confirm the selected upgrades or recovery watches. Scheduled recovery requires separate permission."`
}
