package contract

type StreamTitle struct {
	Kind    string `json:"kind" enum:"movie,series"`
	TMDB    int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Season  int    `json:"season,omitempty" minimum:"0" maximum:"999"`
	Episode int    `json:"episode,omitempty" minimum:"1" maximum:"9999"`
}
type StreamTicket struct {
	Transfer string `json:"transfer,omitempty" doc:"Playback identifier bound to this viewer after the selected release is confirmed."`
	StreamTitle
	ID        string `json:"id"`
	Title     string `json:"title"`
	Viewer    string `json:"viewer"`
	State     string `json:"state" enum:"pending,approved,declined,cancelled"`
	Expires   string `json:"expires" format:"date-time"`
	Automatic bool   `json:"automatic,omitempty"`
}
type StreamTickets struct {
	Items []StreamTicket `json:"items" nullable:"false"`
}
