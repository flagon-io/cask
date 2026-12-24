package contract

// LocalMatchChange references the exact scan reviewed by the administrator.
// TMDB zero removes a manual link. Files and external records are never edited.
type LocalMatchChange struct {
	ItemID string `json:"item_id" pattern:"^cask:library:[a-f0-9]{64}$"`
	Token  string `json:"token" pattern:"^[a-f0-9]{64}$" doc:"Opaque match_token from the reviewed local inventory row"`
	Kind   string `json:"kind" enum:"movie,series"`
	TMDBID int    `json:"tmdb_id" minimum:"0" maximum:"2147483647" doc:"Verified TMDB title ID, or zero to unlink a manual match"`
}
type LocalMatchBatch struct {
	Changes []LocalMatchChange `json:"changes" minItems:"1" maxItems:"12" nullable:"false"`
}
type MatchResult struct {
	Updated int `json:"updated"`
}

// Only discovery supplies canonical metadata on the private catalog endpoint.
type VerifiedMatch struct {
	LocalMatchChange
	Title  string   `json:"title"`
	Year   int      `json:"year"`
	TVDBID int      `json:"tvdb_id"`
	Genres []string `json:"genres,omitempty"`
}
