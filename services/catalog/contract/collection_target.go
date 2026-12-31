package contract

// ShelfTarget is returned only over the authenticated internal service boundary.
type ShelfTarget struct {
	Title      string `json:"title"`
	ProviderID string `json:"provider_id"`
	Lossless   bool   `json:"lossless,omitempty"`
}
