package contract

type Watchlist struct {
	Following *FollowedList `json:"following,omitempty"`
	Revision  int           `json:"revision" minimum:"0"`
	Items     []Media       `json:"items" nullable:"false" maxItems:"100"`
}
type WatchlistChange struct {
	Revision int    `json:"revision" minimum:"0"`
	Kind     string `json:"kind" enum:"movie,series"`
	TMDBID   int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Action   string `json:"action" enum:"save,remove"`
}

type ListSource struct {
	ListID int `json:"list_id" minimum:"1" maximum:"2147483647"`
}

type ListPreview struct {
	ListID int     `json:"list_id"`
	Name   string  `json:"name"`
	Items  []Media `json:"items" nullable:"false" maxItems:"5000"`
}

type WatchlistKey struct {
	Kind   string `json:"kind" enum:"movie,series"`
	TMDBID int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
}

type WatchlistImport struct {
	ListID   int            `json:"list_id" minimum:"1" maximum:"2147483647"`
	Revision int            `json:"revision" minimum:"0"`
	Titles   []WatchlistKey `json:"titles" minItems:"1" maxItems:"100"`
}

// WatchlistFollow takes a fresh snapshot on opt-in. Zero stops the current follow.
type WatchlistFollow struct {
	Revision int `json:"revision" minimum:"0"`
	ListID   int `json:"list_id" minimum:"0" maximum:"2147483647"`
}

type FollowedList struct {
	ListID   int            `json:"list_id"`
	Name     string         `json:"name"`
	Checked  string         `json:"checked" format:"date-time"`
	Next     string         `json:"next" format:"date-time"`
	Problem  string         `json:"problem,omitempty"`
	Baseline []WatchlistKey `json:"baseline" nullable:"false" maxItems:"5000"`
}
