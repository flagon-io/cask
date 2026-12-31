package contract

type DelugeFollowWrite struct {
	MatchTitles bool   `json:"match_titles,omitempty" doc:"Also match unique episode titles in regular season folders. Off by default."`
	RequestID   string `json:"request_id" pattern:"^[a-f0-9]{32}$"`
	Revision    int    `json:"revision" minimum:"0"`
	Action      string `json:"action" enum:"start,stop,check"`
	Binding     string `json:"binding,omitempty" pattern:"^[a-f0-9]{64}$" doc:"Current Deluge queue binding. Required to start."`
}

type DelugeFollow struct {
	MatchTitles bool   `json:"match_titles,omitempty" doc:"Also match unique episode titles in regular season folders. Off by default."`
	Revision    int    `json:"revision" minimum:"1"`
	Binding     string `json:"binding,omitempty"`
	Client      string `json:"client,omitempty"`
	NextCheck   string `json:"next_check,omitempty" format:"date-time"`
	LastCheck   string `json:"last_check,omitempty" format:"date-time"`
	Message     string `json:"message,omitempty"`
}
