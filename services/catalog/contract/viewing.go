package contract

// ViewingReport contains server totals only. No subjects, titles, positions or identifiers.
type ViewingReport struct {
	AsOf          string       `json:"as_of" format:"date-time"`
	RecentViewers int          `json:"recent_viewers" doc:"Distinct viewers saving progress in the last two minutes."`
	Viewers       int          `json:"viewers" doc:"Distinct viewers with saved progress during this UTC window."`
	Videos        int          `json:"videos" doc:"Distinct file generations with progress during this UTC window."`
	Days          []ViewingDay `json:"days" nullable:"false" maxItems:"30"`
}
type ViewingDay struct {
	Date     string `json:"date" format:"date"`
	Starts   int    `json:"starts"`
	Finishes int    `json:"finishes"`
	Seconds  int64  `json:"seconds" doc:"Estimated playback from short forward progress intervals."`
}

// ViewingCheck is an internal, service-authenticated eligibility check. Only
// Discovery knows which requester and import generation own the file.
type ViewingCheck struct {
	Video     string `json:"video"`
	Requester string `json:"requester"`
	Since     string `json:"since"`
	Days      int    `json:"days"`
}
type ViewingDecision struct {
	Video    string `json:"video"`
	Eligible bool   `json:"eligible"`
}
