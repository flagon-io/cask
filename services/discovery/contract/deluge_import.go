package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type DelugeTransfer = acquisition.ExistingTransfer

type DelugeTarget struct {
	ID          string `json:"id" pattern:"^([0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$" doc:"Wanted monitor UUID or approved movie request ID."`
	Revision    int    `json:"revision" minimum:"1"`
	TagRevision int    `json:"tag_revision,omitempty" minimum:"0"`
}

type DelugeImportOption struct {
	DelugeTarget
	ApprovedRequest bool   `json:"approved_request,omitempty" doc:"Fulfills an approved movie request without a separate monitor or download."`
	Key             string `json:"key" pattern:"^[a-f0-9]{64}$"`
	Title           string `json:"title"`
	Name            string `json:"name"`
	Quality         string `json:"quality" enum:"720p,1080p,2160p"`
	Size            int64  `json:"size"`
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
