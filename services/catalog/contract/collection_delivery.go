package contract

// ShelfDelivery is internal. Client paths are never supplied by a browser.
type ShelfDelivery struct {
	Kind       string           `json:"kind"`
	DispatchID string           `json:"dispatch_id"`
	Subfolder  string           `json:"subfolder"`
	Watch      int              `json:"watch"`
	Revision   int64            `json:"revision"`
	ProviderID string           `json:"provider_id"`
	Selection  string           `json:"selection,omitempty"`
	Files      map[string]int64 `json:"files"`
}
