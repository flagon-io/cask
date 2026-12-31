package contract

type VideoIndexSettings struct {
	Revision int    `json:"revision" minimum:"0"`
	Interval string `json:"interval" enum:"manual,hourly,daily,watch" doc:"Watch batches filesystem notifications with a 15 minute reconciliation scan."`
}

type VideoIndexEntry struct {
	File   string `json:"file" doc:"Path relative to the configured media root."`
	Kind   string `json:"kind" enum:"movie,series"`
	Bytes  int64  `json:"bytes" minimum:"0"`
	Issue  string `json:"issue,omitempty" enum:"empty,unlabelled,ambiguous,overlap,parts"`
	Change string `json:"change" enum:"baseline,added,changed,missing,returned"`
	At     string `json:"at" format:"date-time"`
}

type VideoIndexPage struct {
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
