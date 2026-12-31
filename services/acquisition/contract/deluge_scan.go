package contract

// MaxDelugeVideos bounds complete, selected video lists from an existing
// Deluge transfer, including subsequent worker and restore checks.
const MaxDelugeVideos = 500

// DelugeScan is private. A review narrows observations by normalized title
// prefixes per client binding. Confirmation resolves just the opaque IDs.
type DelugeScan struct {
	Watch         bool                `json:"watch,omitempty"`
	RequestTitles []string            `json:"request_titles,omitempty"`
	Titles        map[string][]string `json:"titles,omitempty"`
	After         string              `json:"after,omitempty"`
	Selected      []ExistingTransfer  `json:"selected,omitempty"`
}

type DelugeSource struct {
	ExistingTransfer
	Client   string         `json:"client"`
	Title    string         `json:"title"`
	Snapshot DelugeSnapshot `json:"snapshot"`
}

type DelugePage struct {
	QueueKey    string         `json:"queue_key,omitempty"`
	Observed    int            `json:"observed"`
	Sources     []DelugeSource `json:"sources"`
	Next        string         `json:"next,omitempty"`
	Complete    int            `json:"complete"`
	Skipped     int            `json:"skipped"`
	Unavailable int            `json:"unavailable"`
	Truncated   bool           `json:"truncated"`
}
