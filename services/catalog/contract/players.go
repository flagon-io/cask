package contract

// One viewer's player ordering, independent of permissions and watch progress.
type PlayerPreferences struct {
	Preferred string `json:"preferred" enum:"cask,plex,jellyfin,emby"`
	Fallback  string `json:"fallback" enum:"cask,plex,jellyfin,emby"`
}

type FilePlayers struct {
	Players     []PlayerLink `json:"players" nullable:"false"`
	Unavailable []string     `json:"unavailable" nullable:"false" doc:"Plex connections that could not be checked from Cask."`
}
