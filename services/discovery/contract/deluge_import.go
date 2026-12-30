package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type DelugeTransfer = acquisition.ExistingTransfer

type DelugeTarget struct {
	ID          string `json:"id" pattern:"^([0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$" doc:"Wanted monitor UUID, movie request ID or opaque requested episode token."`
	Revision    int    `json:"revision" minimum:"1"`
	TagRevision int    `json:"tag_revision,omitempty" minimum:"0"`
}

type DelugeImportOption struct {
	DelugeTarget
	RequestedEpisode   bool     `json:"requested_episode,omitempty" doc:"Creates one monitor for a reviewed video within an approved request."`
	AdditionalEpisodes []string `json:"additional_episodes,omitempty" maxItems:"7" doc:"Other episode review IDs covered by this file. Do not also select separate copies of these episodes."`
	ApprovedRequest    bool     `json:"approved_request,omitempty" doc:"Fulfills an approved request without starting another download."`
	Key                string   `json:"key" pattern:"^[a-f0-9]{64}$"`
	Title              string   `json:"title"`
	Name               string   `json:"name"`
	Quality            string   `json:"quality" enum:"720p,1080p,2160p"`
	Size               int64    `json:"size"`
}

type DelugeImportReview struct {
	Options []DelugeImportOption `json:"options" nullable:"false"`
}

type DelugeImportChoice struct {
	DelugeTarget
	Key string `json:"key" pattern:"^[a-f0-9]{64}$"`
}

type DelugeImportBatch struct {
	acquisition.ExistingTransfer
	Choices []DelugeImportChoice `json:"choices" minItems:"1" maxItems:"12" nullable:"false"`
	Confirm bool                 `json:"confirm" doc:"Explicit approval to import the selected completed files into the library. Deluge stays read-only."`
}
