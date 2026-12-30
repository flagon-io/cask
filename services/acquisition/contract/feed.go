package contract

// FeedQuery is an internal, read-only request. A binding identifies an exact
// connection revision. Never accept a URL from the caller.
type FeedQuery struct {
	SourceBinding string `json:"source_binding"`
	Kind          string `json:"kind"`
	Offset        int    `json:"offset"`
}

const FeedPageSize = 50
const FeedPageLimit = 4 // Default for existing connections and older services.
const MaxFeedPages = 20
const MaxFeedWindows = 5

// FeedNotice is only a hint to re-run a search. The raw GUID, delivery URL,
// credentials and download selection never cross this boundary.
type FeedNotice struct {
	// Mirror is independent of the provider's listing ID. Empty for legacy
	// responses and torrents without a verified-format swarm identifier.
	Mirror string `json:"mirror,omitempty"`
	Key    string `json:"key"`
	Title  string `json:"title"`
	TMDBID int    `json:"tmdb_id,omitempty"`
}

type FeedPage struct {
	BudgetResetsAt string       `json:"budget_resets_at,omitempty"`
	Resume         bool         `json:"resume,omitempty"`
	PageLimit      int          `json:"page_limit,omitempty"`
	Source         string       `json:"source"`
	Items          []FeedNotice `json:"items"`
	More           bool         `json:"more"`
}
