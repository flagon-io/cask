package contract

type EpisodeComparison struct {
	InventoryAt     string               `json:"inventory_at" format:"date-time"`
	SeriesMonitored bool                 `json:"series_monitored"`
	LibraryStatus   string               `json:"library_status" enum:"verified,unavailable,ambiguous,unmatched"`
	Episodes        []EpisodeObservation `json:"episodes" maxItems:"10000"`
}

type EpisodeObservation struct {
	SonarrID    int    `json:"sonarr_id,omitempty"`
	Season      int    `json:"season"`
	Episode     int    `json:"episode"`
	Monitored   *bool  `json:"monitored,omitempty" doc:"Sonarr episode flag. Absent for episodes not listed by Sonarr."`
	SonarrFile  bool   `json:"sonarr_file"`
	LibraryFile *bool  `json:"library_file,omitempty" doc:"Absent when library coverage cannot be verified."`
	AirDateUTC  string `json:"air_date_utc,omitempty" format:"date-time"`
}
