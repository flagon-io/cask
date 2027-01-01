// Package contract defines the language-neutral catalog HTTP representation.
package contract

type PlayerLink struct {
	ServerID      string   `json:"-"`
	RecordID      string   `json:"-"`
	MovieEditions []string `json:"movie_editions,omitempty" doc:"Recognized cuts reported for this player destination."`
	SourceID      string   `json:"source_id"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind" enum:"plex,jellyfin,emby"`
	URL           string   `json:"url"`
}

// LocalMetadata is a provider snapshot. File and playback identities stay local.
type LocalMetadata struct {
	Overview       string  `json:"overview,omitempty" maxLength:"1600"`
	PosterURL      string  `json:"poster_url,omitempty" maxLength:"512"`
	RuntimeMinutes int     `json:"runtime_minutes,omitempty"`
	SeasonCount    int     `json:"season_count,omitempty"`
	Rating         float64 `json:"rating,omitempty"`
}

type Item struct {
	// Read-only hints, excluded from ownership and acquisition identities.
	SharedPaths    []string          `json:"-"`
	PlaybackAlias  string            `json:"-"`
	EpisodeLinks   map[[2]int]string `json:"-"`
	MovieParts     int               `json:"movie_parts,omitempty" doc:"Number of parts in a contiguous local movie set."`
	MoviePartIssue bool              `json:"movie_part_issue,omitempty" doc:"Check movie part labels, gaps or duplicates before playing the set."`
	// Eligible local cuts keyed by edition. File identities stay internal.
	EditionKeys map[string]string `json:"-"`

	LooseSeries       bool            `json:"-"`
	DuplicateEpisodes bool            `json:"-"`
	MovieEditions     []string        `json:"movie_editions,omitempty" doc:"Recognized movie cuts reported by the primary source."`
	RefreshPlan       *LibraryRefresh `json:"refresh_plan,omitempty"`
	MetadataToken     string          `json:"metadata_token,omitempty" doc:"Review token for refreshing local metadata without relinking a title."`
	Metadata          *LocalMetadata  `json:"metadata,omitempty"`
	MatchToken        string          `json:"match_token,omitempty" doc:"Review token for eligible local titles without an embedded TMDB tag"`
	LocalTitle        string          `json:"local_title,omitempty" doc:"Original local title for matched or refreshed records"`
	MoviePartKeys     []string        `json:"-"`
	MovieKey          string          `json:"-"`
	MatchAnchor       string          `json:"-"`
	PosterID          string          `json:"poster_id,omitempty" doc:"Opaque catalog poster key. Request through the authenticated posters endpoint."`
	Genres            []string        `json:"genres,omitempty"`
	Added             int64           `json:"-"`
	Recent            int64           `json:"-"`
	LocalPoster       string          `json:"-"`
	OtherSources      []string        `json:"other_sources,omitempty" doc:"Additional matching source IDs in the grouped library view. File counts belong to the primary source only."`
	Players           []PlayerLink    `json:"players,omitempty"`
	IndexedEpisodes   map[[2]int]bool `json:"-"`
	AmbiguousEpisodes bool            `json:"-"`
	ID                string          `json:"id"`
	SourceID          string          `json:"sourceId"`
	ExternalID        int             `json:"externalId,omitempty"`
	SourceRecordID    string          `json:"sourceRecordId,omitempty" doc:"Opaque ID from media-server adapters"`
	Kind              string          `json:"kind" enum:"movie,series"`
	Title             string          `json:"title"`
	Year              int             `json:"year,omitempty"`
	TMDBID            int             `json:"tmdbId,omitempty"`
	TVDBID            int             `json:"tvdbId,omitempty"`
	Monitored         bool            `json:"monitored"`
	FileState         string          `json:"fileState" enum:"has_files,no_files,unknown"`
	FileCount         *int            `json:"fileCount,omitempty"`
}

type Source struct {
	HasPlayer bool   `json:"has_player,omitempty"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enum:"radarr,sonarr,plex,jellyfin,emby,local"`
	Status    string `json:"status" enum:"connected,unavailable"`
	Records   int    `json:"records"`
	Message   string `json:"message,omitempty"`
}

type ContinueItem struct {
	Item  Item          `json:"item"`
	Track PlaybackTrack `json:"track" doc:"Resume from progress, or start the next episode or movie part when progress is absent."`
}

type Inventory struct {
	VideoScan          string         `json:"video_scan,omitempty" format:"date-time"`
	LocalLibrary       bool           `json:"local_library,omitempty" doc:"Local media storage is configured, even when there are no recognized video titles."`
	Genres             []string       `json:"genres,omitempty" doc:"Available library genres before genre selection and pagination."`
	ViewingHistory     []ContinueItem `json:"viewing_history,omitempty" doc:"Latest saved track per local title, including completed playback. Up to 50 titles for this viewer."`
	ContinueWatching   []ContinueItem `json:"continue_watching,omitempty" doc:"Up to twelve local titles in last viewed order for the signed-in viewer."`
	HistoryUnavailable bool           `json:"history_unavailable,omitempty"`
	Sources            []Source       `json:"sources"`
	Items              []Item         `json:"items"`
	Total              int            `json:"total" doc:"Matching rows after the requested grouping and filters"`
	Offset             int            `json:"offset"`
	Limit              int            `json:"limit"`
	RefreshedAt        string         `json:"refreshedAt" format:"date-time"`
}

type Filter struct {
	MatchState  string
	Sort        string
	Genre       string
	GroupTitles bool
	Player      string
	Query       string
	Kind        string
	Offset      int
	Limit       int
}

// Connection is an operator's saved source. Credentials are write-only.
type Connection struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enum:"radarr,sonarr,plex,jellyfin,emby"`
	URL       string `json:"url"`
	PlayerURL string `json:"player_url,omitempty"`
	HasAPIKey bool   `json:"hasApiKey"`
}
type ConnectionList struct {
	ManagersReadOnly bool         `json:"managers_read_only,omitempty" doc:"The operator blocks delegation to Radarr and Sonarr, including queued creates."`
	Connections      []Connection `json:"connections"`
}
type ConnectionInput struct {
	Name      string `json:"name"`
	Kind      string `json:"kind" enum:"radarr,sonarr,plex,jellyfin,emby"`
	URL       string `json:"url"`
	PlayerURL string `json:"player_url,omitempty"`
	APIKey    string `json:"apiKey,omitempty" writeOnly:"true" doc:"Required for new connections; omit to retain the saved key"`
}
type ConnectionTest struct {
	Connected bool   `json:"connected"`
	Records   int    `json:"records"`
	Message   string `json:"message,omitempty"`
}
type ConnectionRemoval struct {
	Removed bool `json:"removed"`
}

const MaxPosterBytes = 5 << 20
