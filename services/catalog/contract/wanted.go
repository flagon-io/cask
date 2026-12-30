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
	Season     *int   `json:"season,omitempty" minimum:"0" maximum:"999" doc:"Season for this episode, including zero for specials. Defaults to the selection season."`
	SonarrID   int    `json:"sonarr_id" minimum:"1"`
	Episode    int    `json:"episode" minimum:"1" maximum:"9999"`
	AirDateUTC string `json:"air_date_utc" format:"date-time"`
}

func (ep WantedEpisode) SeasonNumber(fallback int) int {
	if ep.Season != nil {
		return *ep.Season
	}
	return fallback
}

type SonarrSelection struct {
	Subscription *SonarrSubscription `json:"subscription,omitempty" doc:"Stage the reviewed subscription paused alongside the selected gaps. Omit to stage gaps only."`
	Series       WantedIdentity      `json:"series"`
	Season       int                 `json:"season" minimum:"0" maximum:"999"`
	Episodes     []WantedEpisode     `json:"episodes" maxItems:"250" doc:"Choose at least one gap unless staging a subscription."`
}

type SonarrCheck struct {
	SonarrSelection
	ResolvedTMDBID int `json:"resolved_tmdb_id"`
}

// Older catalogs only check the selection's default season.
type SonarrVerified struct {
	Known                 map[int][]int `json:"known,omitempty"`
	SubscriptionVerified  bool          `json:"subscription_verified,omitempty"`
	Verified              bool          `json:"verified"`
	EpisodeSeasonsChecked bool          `json:"episode_seasons_checked"`
}

type WantedCheck struct {
	Items []WantedIdentity `json:"items" minItems:"1" maxItems:"20"`
}
type WantedVerified struct {
	Verified bool `json:"verified"`
}
