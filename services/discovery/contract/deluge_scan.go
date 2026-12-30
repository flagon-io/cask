package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type WantedDelugeScan struct {
	After string `json:"after,omitempty" pattern:"^[a-f0-9]{64}$" doc:"Continue after the previous page's opaque transfer ID."`
}

type WantedDelugeOption struct {
	DelugeImportOption
	acquisition.ExistingTransfer
	Client        string `json:"client"`
	TransferTitle string `json:"transfer_title"`
}

type WantedDelugePage struct {
	Options     []WantedDelugeOption `json:"options" nullable:"false"`
	Next        string               `json:"next,omitempty"`
	Complete    int                  `json:"complete"`
	Skipped     int                  `json:"skipped"`
	Unavailable int                  `json:"unavailable"`
	Truncated   bool                 `json:"truncated"`
}

type WantedDelugeChoice struct {
	DelugeImportChoice
	acquisition.ExistingTransfer
}

type WantedDelugeBatch struct {
	Choices []WantedDelugeChoice `json:"choices" minItems:"1" maxItems:"12" nullable:"false"`
	Confirm bool                 `json:"confirm"`
}
