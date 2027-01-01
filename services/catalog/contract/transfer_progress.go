package contract

// PlaybackLink is delivered only by Discovery after a verified publication.
type PlaybackLink struct {
	Transfer string `json:"transfer"`
	Video    string `json:"video"`
}
type TransferPosition struct {
	Progress *PlaybackProgress `json:"progress,omitempty"`
	Video    string            `json:"video,omitempty" doc:"Imported file generation when available."`
}
