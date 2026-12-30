package contract

// DelugeScan is private. A review narrows observations by normalized title
// prefixes per client binding. Confirmation resolves just the opaque IDs.
type DelugeScan struct {
	Titles   map[string][]string `json:"titles,omitempty"`
	After    string              `json:"after,omitempty"`
	Selected []ExistingTransfer  `json:"selected,omitempty"`
}

type DelugeSource struct {
	ExistingTransfer
	Client   string         `json:"client"`
	Title    string         `json:"title"`
	Snapshot DelugeSnapshot `json:"snapshot"`
}

type DelugePage struct {
	Sources     []DelugeSource `json:"sources"`
	Next        string         `json:"next,omitempty"`
	Complete    int            `json:"complete"`
	Skipped     int            `json:"skipped"`
	Unavailable int            `json:"unavailable"`
	Truncated   bool           `json:"truncated"`
}
