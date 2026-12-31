package contract

type ShelfSearch struct {
	Completed bool   `json:"completed,omitempty" doc:"Review or copy a previously submitted and fully completed Deluge package. Does not search or send another download."`
	Kind      string `json:"kind" enum:"music,books,audiobooks,magazines,comics"`
	Watch     int    `json:"watch" minimum:"0" maximum:"99"`
	Revision  int64  `json:"revision" minimum:"1"`
	Issue     int    `json:"issue,omitempty" minimum:"0" maximum:"99999"`
	SourceID  string `json:"source_id" format:"uuid"`
	ClientID  string `json:"client_id" format:"uuid"`
	Selection string `json:"selection,omitempty" maxLength:"64" doc:"Leave empty to search only. Confirm one exact listing for submission to the named writable Deluge client."`
}

type ShelfCandidate struct {
	Title     string `json:"title"`
	Bytes     int64  `json:"bytes"`
	Selection string `json:"selection"`
}

type ShelfSearchResult struct {
	Items  []ShelfCandidate `json:"items" nullable:"false" maxItems:"25"`
	Status string           `json:"status" enum:"preview,submitted,needs_review,blocked,ready,imported"`
}
