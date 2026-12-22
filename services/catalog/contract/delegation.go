package contract

// DelegationOptions exposes only operator-selectable values from a saved Arr
// connection. The binding pins a route to its endpoint and adapter type.
type DelegationOptions struct {
	SourceID        string           `json:"source_id"`
	SourceName      string           `json:"source_name"`
	Kind            string           `json:"kind" enum:"movie,series"`
	Binding         string           `json:"binding"`
	QualityProfiles []QualityProfile `json:"quality_profiles"`
	RootFolders     []RootFolder     `json:"root_folders"`
}
type QualityProfile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type RootFolder struct {
	ID        int    `json:"id"`
	Path      string `json:"path"`
	FreeSpace *int64 `json:"free_space,omitempty"`
}
type DelegationTarget struct {
	SourceID         string `json:"source_id" pattern:"^[a-z0-9][a-z0-9_-]{0,47}$"`
	Binding          string `json:"binding" pattern:"^[a-f0-9]{64}$"`
	QualityProfileID int    `json:"quality_profile_id" minimum:"1"`
	RootFolderID     int    `json:"root_folder_id" minimum:"1"`
	RootFolderPath   string `json:"root_folder_path" minLength:"1" maxLength:"2048"`
	SearchOnAdd      bool   `json:"search_on_add"`
}
type DelegationInput struct {
	Target        DelegationTarget `json:"target"`
	Kind          string           `json:"kind"`
	TMDBID        int              `json:"tmdb_id"`
	TVDBID        int              `json:"tvdb_id,omitempty"`
	ReconcileOnly bool             `json:"reconcile_only"`
}
type DelegationResult struct {
	Status  string `json:"status" enum:"delegated,already_managed,blocked,retryable,uncertain,not_found"`
	Message string `json:"message"`
}
