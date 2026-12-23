package contract

// Availability is a read-only identity lookup, not an assertion that a file
// is playable, complete or absent. Movie and series IDs are separate.
type MediaIdentity struct {
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Kind    string `json:"kind" enum:"movie,series"`
	TMDBID  int    `json:"tmdbId" minimum:"1"`
	TVDBID  int    `json:"tvdbId,omitempty"`
}
type AvailabilityQuery struct {
	Items []MediaIdentity `json:"items"`
}
type AvailabilityMatch struct {
	Players []PlayerLink `json:"players,omitempty"`
	MediaIdentity
	State string `json:"state" enum:"on_server,managed,no_match,unknown"`
}
type AvailabilityResult struct {
	Items []AvailabilityMatch `json:"items"`
}
