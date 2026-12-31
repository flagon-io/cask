package contract

// A watch belongs to one shelf. Dates use UTC calendar days.
type IssueDate struct {
	Number int    `json:"number" minimum:"1" maximum:"99999"`
	Date   string `json:"date" format:"date"`
}

type PublicationWatch struct {
	FollowingIssues []IssueDate `json:"following_issues,omitempty" maxItems:"100" doc:"Explicit dates after the first magazine issue. Only with calendar frequency."`
	AlbumArtistID   string      `json:"album_artist_id,omitempty" maxLength:"36" doc:"Match albums by MusicBrainz album artist UUID instead of a name. Music artist watches only."`
	ReleaseGroup    bool        `json:"release_group,omitempty" doc:"Match any edition of this MusicBrainz release group."`
	RequireLossless bool        `json:"require_lossless,omitempty" doc:"Flag music encoded in a lossy format."`
	Author          string      `json:"author,omitempty" maxLength:"160"`
	Title           string      `json:"title,omitempty" maxLength:"160"`
	Identifier      string      `json:"identifier,omitempty" maxLength:"36" doc:"ISBN, ISSN, MusicBrainz release or release group UUID, or numeric Comic Vine volume ID."`
	FirstDate       string      `json:"first_date,omitempty" format:"date"`
	FirstIssue      int         `json:"first_issue,omitempty" minimum:"0" maximum:"99999"`
	Frequency       string      `json:"frequency,omitempty" enum:"weekly,monthly,quarterly,yearly,calendar"`
}

type PublicationSettings struct {
	Revision int64              `json:"revision" minimum:"0"`
	Watches  []PublicationWatch `json:"watches" nullable:"false" maxItems:"100"`
}

type PublicationStatus struct {
	Lossy      int              `json:"lossy,omitempty"`
	Incomplete int              `json:"incomplete,omitempty"`
	Watch      PublicationWatch `json:"watch"`
	Present    int              `json:"present"`
	Conflicts  int              `json:"conflicts"`
	Missing    int              `json:"missing"`
	Gaps       []string         `json:"gaps,omitempty" maxItems:"12"`
	NextDate   string           `json:"next_date,omitempty" format:"date"`
	NextIssue  int              `json:"next_issue,omitempty"`
}

type PublicationReport struct {
	Revision int64               `json:"revision"`
	Failed   bool                `json:"failed"`
	Items    []PublicationStatus `json:"items" nullable:"false" maxItems:"100"`
}
