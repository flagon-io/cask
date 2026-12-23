package contract

import catalog "github.com/flagon-io/cask/services/catalog/contract"

type FulfillmentRouteConfig struct {
	Enabled bool                      `json:"is_enabled"`
	Target  *catalog.DelegationTarget `json:"target,omitempty"`
}
type FulfillmentRoute struct {
	FulfillmentRouteConfig
	Kind     string `json:"kind" enum:"movie,series"`
	Revision int    `json:"revision" minimum:"0"`
}
type FulfillmentRoutes struct {
	MovieRuleRevision int                `json:"movie_rule_revision,omitempty"`
	Routes            []FulfillmentRoute `json:"routes"`
}
type FulfillmentRouteWrite struct {
	FulfillmentRouteConfig
	Revision int `json:"revision"`
}
type ImportConfig struct {
	Mode string `json:"mode" enum:"copy,transcode"`
}
type ImportAction struct {
	ImportConfig
	Revision int `json:"revision"`
}
type FulfillmentAction struct {
	Revision int `json:"revision"`
}

// Fulfillment is independent of request approval and never asserts playback.
type Fulfillment struct {
	NextSearchAt    string `json:"next_search_at,omitempty" format:"date-time"`
	HardlinkImports bool   `json:"hardlink_imports,omitempty"`
	CanImport       bool   `json:"can_import,omitempty"`
	Native          bool   `json:"is_native,omitempty"`
	ID              string `json:"id"`
	Status          string `json:"status" enum:"available,monitoring,waiting,importing,imported,import_failed,submitted,queued,dispatching,retrying,reconciling,delegated,already_managed,blocked,needs_review,cancelled"`
	Revision        int    `json:"revision"`
	Attempts        int    `json:"attempts"`
	Message         string `json:"message"`
	UpdatedAt       string `json:"updated_at" format:"date-time"`
}
