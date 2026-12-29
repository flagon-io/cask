package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type DelugeTransfer = acquisition.ExistingTransfer

type DelugeImportOption struct {
	MonitorTarget
	Key     string `json:"key" pattern:"^[a-f0-9]{64}$"`
	Title   string `json:"title"`
	Name    string `json:"name"`
	Quality string `json:"quality" enum:"720p,1080p,2160p"`
	Size    int64  `json:"size"`
}

type DelugeImportReview struct {
	Options []DelugeImportOption `json:"options" nullable:"false"`
}

type DelugeImportChoice struct {
	MonitorTarget
	Key string `json:"key" pattern:"^[a-f0-9]{64}$"`
}

type DelugeImportBatch struct {
	acquisition.ExistingTransfer
	Choices []DelugeImportChoice `json:"choices" minItems:"1" maxItems:"12" nullable:"false"`
	Confirm bool                 `json:"confirm" doc:"Explicit approval to import the selected completed files into the library. Deluge stays read-only."`
}
