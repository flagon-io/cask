package contract

// CollectionMetadata describes local tags, never a match to a remote provider.
type CollectionMetadata struct {
	Title          string   `json:"title,omitempty"`
	Creator        string   `json:"creator,omitempty"`
	AlbumArtistIDs []string `json:"album_artist_ids,omitempty" doc:"Distinct MusicBrainz UUIDs on albums with multiple credited album artists."`
	AlbumArtistID  string   `json:"album_artist_id,omitempty" doc:"MusicBrainz album artist UUID from local tags."`
	ReleaseGroup   string   `json:"release_group,omitempty"`
	Language       string   `json:"language,omitempty"`
	Narrator       string   `json:"narrator,omitempty"`
	Publisher      string   `json:"publisher,omitempty"`
	Codecs         []string `json:"codecs,omitempty"`
	Chapters       int      `json:"chapters,omitempty"`
	ChapterTitles  []string `json:"chapter_titles,omitempty" maxItems:"12"`
	Unreadable     int      `json:"unreadable,omitempty"`
	Pending        int      `json:"pending,omitempty"`
}

// CollectionEntry is a local inventory observation. Provider identifiers are
// scoped to a collection and are never used as video or playback identifiers.
type CollectionEntry struct {
	ReadingOrder []string            `json:"reading_order,omitempty" maxItems:"32" doc:"First 32 comic files in numeric reading order, including collected and fractional issues."`
	Metadata     *CollectionMetadata `json:"metadata,omitempty"`
	Title        string              `json:"title"`
	Creator      string              `json:"creator,omitempty"`
	ProviderID   string              `json:"provider_id,omitempty"`
	Formats      []string            `json:"formats"`
	Files        int                 `json:"files"`
	Expected     int                 `json:"expected,omitempty"`
	Missing      int                 `json:"missing,omitempty"`
	Gaps         []string            `json:"gaps,omitempty" maxItems:"20"`
	State        string              `json:"state" enum:"complete,incomplete,unverified,conflict"`
}
type CollectionCheck struct {
	Pending    int    `json:"pending,omitempty"`
	CheckedAt  string `json:"checked_at" format:"date-time"`
	Titles     int    `json:"titles"`
	Files      int    `json:"files"`
	Complete   int    `json:"complete"`
	Incomplete int    `json:"incomplete"`
	Conflicts  int    `json:"conflicts"`
}
type CollectionPage struct {
	Watches *PublicationReport `json:"watches,omitempty"`
	Kind    string             `json:"kind" enum:"music,books,audiobooks,comics,magazines"`
	Items   []CollectionEntry  `json:"items" nullable:"false"`
	Total   int                `json:"total"`
	History []CollectionCheck  `json:"history" nullable:"false" maxItems:"20"`
}
