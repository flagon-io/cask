package contract

type RestrictedAccess struct {
	Enabled bool `json:"enabled"`
}

type RestrictedSearch struct {
	Query   string `json:"query,omitempty" maxLength:"120"`
	Offset  int    `json:"offset,omitempty" minimum:"0" maximum:"20500"`
	Missing bool   `json:"missing,omitempty"`
}

type RestrictedWatch struct {
	Revision   int    `json:"revision" minimum:"0"`
	Provider   string `json:"provider" enum:"stashdb,tpdb"`
	ProviderID string `json:"provider_id" format:"uuid"`
	Title      string `json:"title" minLength:"1" maxLength:"200"`
	Follow     bool   `json:"follow"`
}

type RestrictedEntry struct {
	Title      string `json:"title"`
	Studio     string `json:"studio,omitempty"`
	Provider   string `json:"provider,omitempty"`
	ProviderID string `json:"provider_id,omitempty"`
	Files      int    `json:"files"`
	Watched    bool   `json:"watched"`
	Status     string `json:"status" enum:"available,missing,unmatched,conflict"`
}

type RestrictedPage struct {
	Items    []RestrictedEntry `json:"items" nullable:"false" maxItems:"50"`
	Total    int               `json:"total"`
	Missing  int               `json:"missing"`
	Revision int               `json:"revision"`
}

type RestrictedRevision struct {
	Revision int `json:"revision"`
}
