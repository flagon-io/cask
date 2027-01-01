package contract

type MovieWatch struct {
	Retained  bool     `json:"retained,omitempty" doc:"Playback joined an existing approved download."`
	NextCheck string   `json:"next_check,omitempty" format:"date-time" doc:"Next scheduled search or transfer check."`
	Sources   int      `json:"sources,omitempty" doc:"Number of sources configured for this search."`
	Searches  int      `json:"searches,omitempty" doc:"Completed search attempts for this job."`
	Hold      string   `json:"hold,omitempty" enum:"release,storage,backoff,scheduled" doc:"Why the search or download is waiting."`
	State     string   `json:"state" doc:"Current playback preparation state for the selected movie or episode."`
	Message   string   `json:"message,omitempty"`
	Transfer  string   `json:"transfer,omitempty" doc:"Confirmed Cask Torrent transfer, if available."`
	Progress  *float64 `json:"progress,omitempty"`
}
