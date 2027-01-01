package contract

// LibraryRules stores the named filters for one account or the household.
// Each scope has its own revision. Membership is evaluated when opened.
type LibraryRules struct {
	Revision int           `json:"revision" minimum:"0"`
	Rules    []LibraryRule `json:"rules" maxItems:"24" nullable:"false"`
}

type LibraryRule struct {
	Name   string `json:"name" minLength:"1" maxLength:"60"`
	Query  string `json:"query,omitempty" maxLength:"200"`
	Genre  string `json:"genre,omitempty" maxLength:"100"`
	Kind   string `json:"kind,omitempty" enum:"movie,series"`
	Player string `json:"player,omitempty" pattern:"^[a-z0-9][a-z0-9_-]{0,47}$"`
	Sort   string `json:"sort,omitempty" enum:"title_desc,year_desc,year_asc,recent,added"`
}
