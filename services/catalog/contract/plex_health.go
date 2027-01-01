package contract

// PlexCheck is sent only to Notifications. Never include credentials, server
// addresses, library names or error bodies in a check.
type PlexCheck struct {
	SourceID     string `json:"source_id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Milliseconds int64  `json:"milliseconds"`
}
