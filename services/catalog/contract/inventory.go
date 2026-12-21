// Package contract defines the language-neutral catalog HTTP representation.
package contract

type Item struct {
	ID         string `json:"id"`
	SourceID   string `json:"sourceId"`
	ExternalID int    `json:"externalId"`
	Kind       string `json:"kind" enum:"movie,series"`
	Title      string `json:"title"`
	Year       int    `json:"year,omitempty"`
	TMDBID     int    `json:"tmdbId,omitempty"`
	TVDBID     int    `json:"tvdbId,omitempty"`
	Monitored  bool   `json:"monitored"`
	FileState  string `json:"fileState" enum:"has_files,no_files,unknown"`
	FileCount  *int   `json:"fileCount,omitempty"`
}

type Source struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind" enum:"radarr,sonarr"`
	Status  string `json:"status" enum:"connected,unavailable"`
	Records int    `json:"records"`
	Message string `json:"message,omitempty"`
}

type Inventory struct {
	Sources     []Source `json:"sources"`
	Items       []Item   `json:"items"`
	Total       int      `json:"total" doc:"Matching source records, not deduplicated titles"`
	Offset      int      `json:"offset"`
	Limit       int      `json:"limit"`
	RefreshedAt string   `json:"refreshedAt" format:"date-time"`
}

type Filter struct {
	Query  string
	Kind   string
	Offset int
	Limit  int
}
