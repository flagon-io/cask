package contract

// VideoScan reports a complete local inventory without disclosing filenames.
type VideoScan struct {
	State       string `json:"state" enum:"waiting,scanning,ready,unavailable,disabled"`
	Interval    string `json:"interval,omitempty" enum:"manual,hourly,daily,watch"`
	WatchStatus string `json:"watch_status,omitempty" enum:"active,fallback,starting"`
	LastScan    string `json:"last_scan,omitempty" format:"date-time"`
	Movies      int    `json:"movies"`
	Episodes    int    `json:"episodes"`
	Issues      int    `json:"issues"`
}

type VideoIndexSettings struct {
	Streams *bool `json:"streams,omitempty" doc:"Opt in to bounded background stream inspections alongside automatic file scans. Omit to preserve the setting."`

	Revision int    `json:"revision" minimum:"0"`
	Interval string `json:"interval" enum:"manual,hourly,daily,watch" doc:"Watch batches filesystem notifications with a 15 minute reconciliation scan."`
}

type VideoStreams struct {
	State       string `json:"state" enum:"ok,no_audio,unknown,rescan"`
	Checked     string `json:"checked" format:"date-time"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Video       string `json:"video,omitempty"`
	Audio       string `json:"audio,omitempty" doc:"First recognized audio codec excluding labelled commentary."`
	AudioTracks int    `json:"audio_tracks"`
	Subtitles   int    `json:"subtitles"`
}

type VideoIndexEntry struct {
	Streams *VideoStreams `json:"streams,omitempty"`

	File   string `json:"file" doc:"Path relative to the configured media root."`
	Kind   string `json:"kind" enum:"movie,series"`
	Bytes  int64  `json:"bytes" minimum:"0"`
	Issue  string `json:"issue,omitempty" enum:"empty,unlabelled,ambiguous,overlap,parts"`
	Change string `json:"change" enum:"baseline,added,changed,missing,returned"`
	At     string `json:"at" format:"date-time"`
}

type VideoGrowth struct {
	Bytes          int64  `json:"bytes" doc:"Logical size of all present videos. Hardlinks count once per indexed path."`
	Since          string `json:"since" format:"date-time"`
	ChangeBytes    int64  `json:"change_bytes"`
	ProjectedBytes *int64 `json:"projected_bytes,omitempty" doc:"Projected logical bytes in 30 days, when at least seven days of scan history are available."`
}

type VideoIndexPage struct {
	Growth         *VideoGrowth `json:"growth,omitempty"`
	Unchecked      int          `json:"unchecked" doc:"Present videos without an inspection matching their indexed file identity."`
	StreamWarnings int          `json:"stream_warnings"`
	Inspecting     bool         `json:"inspecting,omitempty"`

	WatchStatus string             `json:"watch_status,omitempty" enum:"starting,active,fallback" doc:"Fallback means directory notifications are unavailable and a periodic scan will retry."`
	Settings    VideoIndexSettings `json:"settings"`
	LastScan    string             `json:"last_scan,omitempty" format:"date-time"`
	Failed      bool               `json:"failed"`
	Present     int                `json:"present"`
	Missing     int                `json:"missing"`
	Issues      int                `json:"issues"`
	Total       int                `json:"total"`
	Entries     []VideoIndexEntry  `json:"entries" nullable:"false"`
}
