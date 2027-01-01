package contract

type RequesterRetention struct {
	Account string `json:"account" minLength:"1" maxLength:"256"`
	Keep    bool   `json:"keep"`
	Days    int    `json:"days" minimum:"1" maximum:"3650"`
}

type RetentionPolicy struct {
	WatchDays  int                  `json:"watch_days,omitempty" minimum:"0" maximum:"3650" doc:"When positive require requester completion, no unfinished views, and this many quiet days. Zero disables the viewing requirement."`
	Revision   int                  `json:"revision" minimum:"0"`
	Enabled    bool                 `json:"enabled"`
	Threshold  int                  `json:"threshold" minimum:"1" maximum:"100" doc:"Minimum percent used on the library filesystem."`
	Limit      int                  `json:"limit" minimum:"1" maximum:"50" doc:"Maximum files in one cleanup batch per 24 hours."`
	Days       int                  `json:"days" minimum:"1" maximum:"3650" doc:"Minimum days since import or last job change."`
	Kind       string               `json:"kind" enum:"movie,series,both"`
	Keep       []string             `json:"keep" maxItems:"2000" uniqueItems:"true" nullable:"false" doc:"Protected title keys. Applies across editions and seasons."`
	Requesters []RequesterRetention `json:"requesters" maxItems:"500" nullable:"false"`
}

type RetentionWrite struct {
	Policy  RetentionPolicy `json:"policy"`
	Confirm bool            `json:"confirm" doc:"Acknowledge delayed permanent removal when enabling automatic cleanup."`
}

type RetentionItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Key         string `json:"key"`
	Requester   string `json:"requester,omitempty"`
	Bytes       int64  `json:"bytes"`
	Reason      string `json:"reason"`
	Eligible    bool   `json:"eligible"`
	RemoveAfter string `json:"remove_after,omitempty" format:"date-time"`
}

type RetentionReport struct {
	Policy       RetentionPolicy `json:"policy"`
	StorageKnown bool            `json:"storage_known"`
	UsedPercent  int             `json:"used_percent"`
	Items        []RetentionItem `json:"items" nullable:"false"`
	Message      string          `json:"message,omitempty"`
	LastCheck    string          `json:"last_check,omitempty" format:"date-time"`
}
