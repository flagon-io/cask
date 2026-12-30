package contract

// SonarrSubscription describes the reviewed season policy for future episodes.
type SonarrSubscription struct {
	Seasons    []int  `json:"seasons" nullable:"false" maxItems:"1000" uniqueItems:"true" doc:"Monitored seasons at review. Zero denotes specials."`
	Through    int    `json:"through" minimum:"0" maximum:"999" doc:"Highest season number present in Sonarr at review."`
	NewSeasons bool   `json:"new_seasons" doc:"Monitor subsequently announced regular seasons above through."`
	Snapshot   string `json:"snapshot" pattern:"^[a-f0-9]{64}$" doc:"Binds the policy and episode inventory to the reviewed Sonarr series."`
}

type EpisodeComparison struct {
	Subscription    *SonarrSubscription  `json:"subscription,omitempty" doc:"Available when Sonarr reports a complete monitoring policy."`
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
