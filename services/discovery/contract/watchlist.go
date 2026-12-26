package contract

type Watchlist struct {
	Revision int     `json:"revision" minimum:"0"`
	Items    []Media `json:"items" nullable:"false" maxItems:"100"`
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
	Items  []Media `json:"items" nullable:"false" maxItems:"100"`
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
