package contract

// A watch targets an author directory, a particular ISBN edition or a
// numbered run of one serial. The publication date is a UTC calendar date.
type PublicationWatch struct {
	Author     string `json:"author,omitempty" maxLength:"160"`
	Title      string `json:"title,omitempty" maxLength:"160"`
	Identifier string `json:"identifier,omitempty" maxLength:"24" doc:"ISBN for an edition or ISSN for a periodical."`
	FirstDate  string `json:"first_date,omitempty" format:"date"`
	FirstIssue int    `json:"first_issue,omitempty" minimum:"0" maximum:"99999"`
	Frequency  string `json:"frequency,omitempty" enum:"weekly,monthly,quarterly,yearly"`
}

type PublicationSettings struct {
	Revision int64              `json:"revision" minimum:"0"`
	Watches  []PublicationWatch `json:"watches" nullable:"false" maxItems:"100"`
}

type PublicationStatus struct {
	Watch     PublicationWatch `json:"watch"`
	Present   int              `json:"present"`
	Conflicts int              `json:"conflicts"`
	Missing   int              `json:"missing"`
	Gaps      []string         `json:"gaps,omitempty" maxItems:"12"`
	NextDate  string           `json:"next_date,omitempty" format:"date"`
	NextIssue int              `json:"next_issue,omitempty"`
}

type PublicationReport struct {
	Revision int64               `json:"revision"`
	Failed   bool                `json:"failed"`
	Items    []PublicationStatus `json:"items" nullable:"false" maxItems:"100"`
}
