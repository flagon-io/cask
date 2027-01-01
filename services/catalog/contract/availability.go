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

// PlaybackFileID identifies the same visible file generation in Library
// and during upgrade review without disclosing its path.
func PlaybackFileID(path string, size, modified int64) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d:%d", path, size, modified))))
}

// MovieFileKey compares the same library-relative file across services
// without sending its path. The path is always the visible destination.
func MovieFileKey(path string, device, inode uint64, size, modified int64) string {
	if inode == 0 || size <= 0 {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d:%d:%d:%d", path, device, inode, size, modified))))
}

type MovieExchange struct {
	RecoveryProof string `json:"recovery_proof,omitempty"`
	MovieEdition  string `json:"movie_edition,omitempty"`
	RestoreItemID string `json:"restore_item_id,omitempty"`
	TMDBID        int    `json:"tmdb_id"`
	Current       string `json:"current"`
	Next          string `json:"next"`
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

// An empty linked series disappears from inventory. Fresh recovery checks
// bind it to the saved title directory even when the last episode is gone.
type SeriesRecovery struct {
	ItemID string `json:"item_id"`
	Inode  uint64 `json:"inode"`
}

type AvailabilityQuery struct {
	RecoverParts  []string        `json:"recover_parts,omitempty"`
	RecoverSeries *SeriesRecovery `json:"recover_series,omitempty"`
	Items         []MediaIdentity `json:"items"`
}
type AvailabilityMatch struct {
	LocalPlayback      bool         `json:"local_playback,omitempty"`
	MovieRecoveryProof string       `json:"movie_recovery_proof,omitempty"`
	LocalSeriesID      string       `json:"local_series_id,omitempty"`
	LocalMovieID       string       `json:"local_movie_id,omitempty"`
	LocalMovieKey      string       `json:"local_movie_key,omitempty"`
	LinkedMovieKey     string       `json:"linked_movie_key,omitempty"`
	LinkedSeriesID     string       `json:"linked_series_id,omitempty"`
	MovieEditions      []string     `json:"movie_editions,omitempty"`
	Players            []PlayerLink `json:"players,omitempty"`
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
