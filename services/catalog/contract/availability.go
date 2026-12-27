package contract

import (
	"crypto/sha256"
	"fmt"
)

// LibraryItemID binds a local title to its exact top-level root and folder
// label. Only Catalog can confirm that this identity has a reviewed link.
func LibraryItemID(kind, root, label string) string {
	return fmt.Sprintf("cask:library:%x", sha256.Sum256([]byte(kind+"/"+root+"/"+label)))
}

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
	LinkedSeriesID string       `json:"linked_series_id,omitempty"`
	MovieEditions  []string     `json:"movie_editions,omitempty"`
	Players        []PlayerLink `json:"players,omitempty"`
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
