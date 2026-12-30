package contract

// ApprovalURL carries a temporary browser challenge. The resulting access
// credential never crosses the Discovery service boundary.
type WatchlistApproval struct {
	LinkID      string `json:"link_id" format:"uuid"`
	ApprovalURL string `json:"approval_url"`
	Expires     string `json:"expires" format:"date-time"`
}

type AccountWatchlistChange struct {
	Action string `json:"action" enum:"connect,refresh,disconnect"`
	LinkID string `json:"link_id" format:"uuid"`
}

type AccountWatchlist struct {
	LinkID  string  `json:"link_id,omitempty" format:"uuid"`
	Checked string  `json:"checked,omitempty" format:"date-time"`
	Next    string  `json:"next,omitempty" format:"date-time"`
	Problem string  `json:"problem,omitempty"`
	Items   []Media `json:"items" nullable:"false" maxItems:"40"`
	Total   int     `json:"total"`
	Offset  int     `json:"offset"`
}
