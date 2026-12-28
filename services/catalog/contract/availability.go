package contract

// Availability is a read-only identity lookup, not an assertion that a file
// is playable, complete or absent. Movie and series IDs are separate.
type MediaIdentity struct {
	MovieEdition string `json:"movie_edition,omitempty"`
	Season       int    `json:"season,omitempty"`
	Episode      int    `json:"episode,omitempty"`
	Kind         string `json:"kind" enum:"movie,series"`
	TMDBID       int    `json:"tmdbId" minimum:"1"`
	TVDBID       int    `json:"tvdbId,omitempty"`
}
type AvailabilityQuery struct {
	Items []MediaIdentity `json:"items"`
}
type AvailabilityMatch struct {
	MovieEditions []string     `json:"movie_editions,omitempty"`
	Players       []PlayerLink `json:"players,omitempty"`
	MediaIdentity
	State string `json:"state" enum:"on_server,managed,no_match,unknown"`
}
type AvailabilityResult struct {
	Items []AvailabilityMatch `json:"items"`
}

// SeasonLookup is an internal read-only inventory lookup. It never authorizes a grab.
type SeasonLookup struct {
	TMDBID   int   `json:"tmdb_id"`
	TVDBID   int   `json:"tvdb_id,omitempty"`
	Season   int   `json:"season"`
	Episodes []int `json:"episodes"`
}
