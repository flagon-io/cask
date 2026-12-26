package contract

// Requesters only receive milestones for their own request ID.
type FulfillmentMilestone struct {
	ID     string `json:"id" format:"uuid"`
	At     string `json:"at" format:"date-time"`
	Status string `json:"status" enum:"monitoring,queued,waiting,submitted,importing,imported,available,delegated,already_managed,blocked,needs_review,cancelled,retrying,reconciling,import_failed,client_failed,automatic_retry,skipped,unavailable,stalled,removed"`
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
