package contract

type MovieWatch struct {
	State    string   `json:"state" doc:"Approval or current fulfillment state of this movie request."`
	Message  string   `json:"message,omitempty"`
	Transfer string   `json:"transfer,omitempty" doc:"Confirmed Cask Torrent transfer, if available."`
	Progress *float64 `json:"progress,omitempty"`
}
