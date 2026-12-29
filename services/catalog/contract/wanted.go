package contract

// WantedIdentity binds a reviewed row to one source and its provider IDs.
type WantedIdentity struct {
	ID       string `json:"id" minLength:"1" maxLength:"256"`
	SourceID string `json:"source_id" minLength:"1" maxLength:"128"`
	Kind     string `json:"kind" enum:"movie,series"`
	TMDBID   int    `json:"tmdb_id,omitempty" minimum:"0" maximum:"2147483647"`
	TVDBID   int    `json:"tvdb_id,omitempty" minimum:"0" maximum:"2147483647"`
}

type WantedCheck struct {
	Items []WantedIdentity `json:"items" minItems:"1" maxItems:"20"`
}
type WantedVerified struct {
	Verified bool `json:"verified"`
}
