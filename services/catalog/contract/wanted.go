package contract

// WantedIdentity binds a reviewed row to one source and its provider IDs.
type WantedIdentity struct {
	ID       string `json:"id" minLength:"1" maxLength:"256"`
	SourceID string `json:"source_id" minLength:"1" maxLength:"128"`
	Kind     string `json:"kind" enum:"movie,series"`
	TMDBID   int    `json:"tmdb_id,omitempty" minimum:"0" maximum:"2147483647"`
	TVDBID   int    `json:"tvdb_id,omitempty" minimum:"0" maximum:"2147483647"`
}

type WantedEpisode struct {
	SonarrID   int    `json:"sonarr_id" minimum:"1"`
	Episode    int    `json:"episode" minimum:"1" maximum:"9999"`
	AirDateUTC string `json:"air_date_utc" format:"date-time"`
}

type SonarrSelection struct {
	Series   WantedIdentity  `json:"series"`
	Season   int             `json:"season" minimum:"0" maximum:"999"`
	Episodes []WantedEpisode `json:"episodes" minItems:"1" maxItems:"250"`
}

type SonarrCheck struct {
	SonarrSelection
	ResolvedTMDBID int `json:"resolved_tmdb_id"`
}

type WantedCheck struct {
	Items []WantedIdentity `json:"items" minItems:"1" maxItems:"20"`
}
type WantedVerified struct {
	Verified bool `json:"verified"`
}
