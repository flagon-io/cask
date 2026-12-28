package contract

type ComparisonRecord struct {
	SourceID  string `json:"source_id"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	TMDBID    int    `json:"tmdb_id,omitempty"`
	TVDBID    int    `json:"tvdb_id,omitempty"`
	Monitored *bool  `json:"monitored,omitempty"`
	FileCount *int   `json:"file_count,omitempty"`
}

type ComparisonGroup struct {
	SonarrID    string             `json:"sonarr_id,omitempty" doc:"Sonarr record available for on-demand season comparison."`
	ID          string             `json:"id" doc:"Representative inventory record ID for this snapshot"`
	Kind        string             `json:"kind" enum:"movie,series"`
	Status      string             `json:"status" enum:"conflict,duplicate,unidentified,incomplete,manager_only,library_only,shared"`
	Records     []ComparisonRecord `json:"records" doc:"Up to twelve observations linked by provider ID. Conflicting groups are for review only."`
	RecordCount int                `json:"record_count"`
}

type Comparison struct {
	RefreshedAt      string            `json:"refreshed_at" format:"date-time"`
	ManagersReadOnly bool              `json:"managers_read_only" doc:"The operator has blocked Radarr and Sonarr delegation."`
	Sources          []Source          `json:"sources"`
	Counts           map[string]int    `json:"counts" doc:"Group counts by status before status selection and pagination."`
	Groups           []ComparisonGroup `json:"groups"`
	Total            int               `json:"total"`
}
