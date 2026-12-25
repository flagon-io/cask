package contract

type TitleBlock struct {
	Media     Media  `json:"media"`
	Reason    string `json:"reason,omitempty" maxLength:"240" doc:"Administrator note. Never shared with requesters."`
	CreatedAt string `json:"created_at" format:"date-time"`
}
type RequestBlocklist struct {
	Revision int          `json:"revision"`
	Items    []TitleBlock `json:"items" maxItems:"500"`
}
type BlockChange struct {
	Action   string `json:"action" enum:"block,unblock"`
	Kind     string `json:"kind" enum:"movie,series"`
	TMDBID   int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Revision int    `json:"revision" minimum:"0"`
	Reason   string `json:"reason,omitempty" maxLength:"240"`
}
