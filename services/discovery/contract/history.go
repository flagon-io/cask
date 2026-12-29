package contract

// Requesters only receive milestones within their authorized request scope.
type FulfillmentMilestone struct {
	ID     string `json:"id" format:"uuid"`
	At     string `json:"at" format:"date-time"`
	Status string `json:"status" enum:"monitoring,queued,waiting,submitted,importing,imported,available,delegated,already_managed,blocked,needs_review,cancelled,retrying,reconciling,import_failed,client_failed,automatic_retry,stall_retry,skipped,unavailable,stalled,removed"`
}

type FulfillmentEvent struct {
	FulfillmentMilestone
	Media      Media  `json:"media"`
	Request    bool   `json:"request"`
	SeasonPack bool   `json:"season_pack"`
	Release    string `json:"release,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Failure    bool   `json:"failure"`
}

type FulfillmentPage struct {
	Items []FulfillmentEvent `json:"items" nullable:"false"`
	Total int                `json:"total"`
}

type RequestEpisode struct {
	Season  int                    `json:"season" minimum:"0" maximum:"999"`
	Episode int                    `json:"episode" minimum:"1" maximum:"9999"`
	Name    string                 `json:"name,omitempty"`
	Status  string                 `json:"status" enum:"upcoming,searching,active,submitted,available,attention,paused,removed"`
	History []FulfillmentMilestone `json:"history" nullable:"false" maxItems:"50" doc:"Up to 50 retained changes since approval, oldest first. Combined files share milestones."`
}

type RequestEpisodePage struct {
	Items []RequestEpisode `json:"items" nullable:"false"`
	Total int              `json:"total" doc:"Matching tracked episodes including removed episodes with retained history."`
}
