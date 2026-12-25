package contract

type SavedSearch struct {
	ID       string `json:"id" format:"uuid"`
	Name     string `json:"name" minLength:"1" maxLength:"64"`
	Kind     string `json:"kind" enum:"movie,series,all"`
	Query    string `json:"query" maxLength:"200"`
	Release  string `json:"release" enum:"released,upcoming,all"`
	Sort     string `json:"sort" enum:"popular,newest,rating"`
	Region   string `json:"region" pattern:"^[A-Z]{2}$"`
	Provider int    `json:"provider_id" minimum:"0" maximum:"2147483647"`
	Year     int    `json:"year" minimum:"0" maximum:"9999"`
	Genre    int    `json:"genre" minimum:"0" maximum:"2147483647"`
	Rating   int    `json:"min_rating" minimum:"0" maximum:"10"`
	Pinned   bool   `json:"pinned" doc:"Show as a personal Discover shelf. Up to three per account."`
}

type SavedSearches struct {
	Revision int           `json:"revision" minimum:"0"`
	Items    []SavedSearch `json:"items" nullable:"false" maxItems:"20"`
}
