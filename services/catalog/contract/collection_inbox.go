package contract

// An empty selection previews only. A digest binds confirmation to one
// observed package and the current shelf watches. No caller-supplied paths.
type CollectionInboxRequest struct {
	Selection string `json:"selection,omitempty" maxLength:"64"`
}

type CollectionOffer struct {
	Selection string          `json:"selection"`
	Folder    string          `json:"folder"`
	Item      CollectionEntry `json:"item"`
	Bytes     int64           `json:"bytes"`
}

type CollectionInbox struct {
	Offers   []CollectionOffer `json:"offers" nullable:"false" maxItems:"32"`
	Skipped  int               `json:"skipped"`
	Imported bool              `json:"imported"`
}
