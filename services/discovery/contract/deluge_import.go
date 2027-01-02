package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type DelugeTransfer = acquisition.ExistingTransfer

// DelugeTitle is an explicit administrator selection. Discovery resolves all
// metadata and episode numbers again before registering any new monitors.
type DelugeTitle struct {
	Kind         string `json:"kind" enum:"movie,series"`
	TMDBID       int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	MovieEdition string `json:"movie_edition,omitempty" maxLength:"40"`
}

type DelugeReview struct {
	acquisition.ExistingTransfer
	Title *DelugeTitle `json:"title,omitempty" doc:"Match only this title for a one-time import without an existing monitor or request."`
}

type DelugeTarget struct {
	ID          string `json:"id" pattern:"^([0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$" doc:"Wanted monitor UUID, movie request ID or opaque review token for a new monitor."`
	Revision    int    `json:"revision" minimum:"1"`
	TagRevision int    `json:"tag_revision,omitempty" minimum:"0"`
}

type DelugeImportOption struct {
	AirDate      string   `json:"air_date,omitempty" doc:"Verified broadcast date used to identify this episode instead of a numbered filename."`
	EpisodeTitle string   `json:"episode_title,omitempty" doc:"Unique episode title matched in a regular season folder instead of a numbered filename."`
	Parts        []string `json:"parts,omitempty" maxItems:"12" doc:"Ordered movie filenames. Approving this choice imports every listed part together."`
	DelugeTarget
	RequestedEpisode   bool     `json:"requested_episode,omitempty" doc:"Creates one monitor for a reviewed video within an approved request."`
	AdditionalEpisodes []string `json:"additional_episodes,omitempty" maxItems:"7" doc:"Other episode review IDs covered by this file. Do not also select separate copies of these episodes."`
	ApprovedRequest    bool     `json:"approved_request,omitempty" doc:"Fulfills an approved request without starting another download."`
	Key                string   `json:"key" pattern:"^[a-f0-9]{64}$"`
	Title              string   `json:"title"`
	Name               string   `json:"name"`
	Quality            string   `json:"quality" enum:"480p,576p,720p,1080p,2160p"`
	Size               int64    `json:"size"`
}

type DelugeAssignmentFile struct {
	Key  string `json:"key" pattern:"^[a-f0-9]{64}$"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type DelugeAssignmentTarget struct {
	DelugeTarget
	Assignment      string `json:"assignment" pattern:"^[a-f0-9]{64}$" doc:"Review token for the exact approved request or monitor and episode identity."`
	Title           string `json:"title"`
	ApprovedRequest bool   `json:"approved_request,omitempty"`
}

type DelugeAssignmentGroup struct {
	Quality string                   `json:"quality" enum:"480p,576p,720p,1080p,2160p"`
	Files   []DelugeAssignmentFile   `json:"files" nullable:"false"`
	Targets []DelugeAssignmentTarget `json:"targets" nullable:"false"`
}

type DelugeImportReview struct {
	Assignments []DelugeAssignmentGroup `json:"assignments,omitempty" doc:"Videos without usable labels. An administrator must explicitly pair each chosen file with a target in its group."`
	Options     []DelugeImportOption    `json:"options" nullable:"false"`
}

type DelugeImportChoice struct {
	Assignment string `json:"assignment,omitempty" pattern:"^[a-f0-9]{64}$" doc:"Only for an explicit assignment from the selected transfer review. Use the file key and chosen target together."`
	DelugeTarget
	Key string `json:"key" pattern:"^[a-f0-9]{64}$"`
}

type DelugeImportBatch struct {
	acquisition.ExistingTransfer
	Title   *DelugeTitle         `json:"title,omitempty" doc:"Repeat the exact title from the one-time review. Only selected videos become Wanted monitors."`
	Choices []DelugeImportChoice `json:"choices" minItems:"1" maxItems:"12" nullable:"false"`
	Confirm bool                 `json:"confirm" doc:"Explicit approval to import the selected completed files into the library. Deluge stays read-only."`
}
