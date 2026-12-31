package contract

type ConversionControl struct {
	Paused bool `json:"paused" doc:"Hold waiting conversions. Active conversions finish normally."`
}
type ConversionSettings struct {
	ConversionControl
	Revision int `json:"revision" minimum:"0"`
}
type ConversionProgress struct {
	Disc     int     `json:"disc,omitempty" minimum:"1" maximum:"12" doc:"Disc being encoded. Times and speed refer to this disc."`
	Discs    int     `json:"discs,omitempty" minimum:"2" maximum:"12"`
	Seconds  float64 `json:"seconds" minimum:"0" doc:"Media time processed so far."`
	Duration float64 `json:"duration,omitempty" doc:"Estimated input duration in seconds when known."`
	Speed    float64 `json:"speed,omitempty" doc:"Processing speed relative to real time."`
}
type ConversionItem struct {
	KeepSubtitles bool                `json:"keep_subtitles,omitempty"`
	RequestID     string              `json:"request_id" pattern:"^[a-f0-9]{32}$"`
	Revision      int                 `json:"revision" minimum:"1"`
	CanStop       bool                `json:"can_stop,omitempty"`
	MaxOutputGiB  int                 `json:"max_output_gib,omitempty" minimum:"0" maximum:"1048576" doc:"Maximum total MKV output size for the movie in GiB. Zero disables the limit."`
	Progress      *ConversionProgress `json:"progress,omitempty"`
	Title         string              `json:"title"`
	Year          string              `json:"year"`
	Mode          string              `json:"mode" enum:"transcode,selective"`
	Status        string              `json:"status" enum:"waiting,importing,import_failed,imported"`
	Message       string              `json:"message"`
	UpdatedAt     string              `json:"updated_at" format:"date-time"`
}
type EncoderChoice struct {
	Encoder string `json:"encoder" enum:"cpu,nvenc,vaapi"`
}
type EncoderWrite struct {
	EncoderChoice
	Revision int `json:"revision"`
}
type LibraryConversion struct {
	MaxSourcePercent int                 `json:"max_source_percent,omitempty" minimum:"0" maximum:"200" doc:"Compatible copies only. Output byte limit as a percentage of the verified original. Zero disables this limit."`
	MonitorID        string              `json:"monitor_id" format:"uuid"`
	Revision         int                 `json:"revision" minimum:"1"`
	CanStop          bool                `json:"can_stop,omitempty"`
	Progress         *ConversionProgress `json:"progress,omitempty"`
	Title            string              `json:"title"`
	Status           string              `json:"status" enum:"waiting,importing,import_failed,imported"`
	Message          string              `json:"message"`
	UpdatedAt        string              `json:"updated_at" format:"date-time"`
}
type ConversionQueue struct {
	Library      []LibraryConversion `json:"library" nullable:"false" maxItems:"50" doc:"Compatible copies on paused monitors. Counts include both lists."`
	LibraryTotal int                 `json:"library_total"`
	EncoderChoice
	ConversionSettings
	Active     int              `json:"active"`
	Waiting    int              `json:"waiting"`
	Failed     int              `json:"failed"`
	Completed  int              `json:"completed"`
	Serialized bool             `json:"serialized" doc:"Library writes are serialized to protect the free space reserve."`
	Items      []ConversionItem `json:"items" nullable:"false" maxItems:"50" doc:"Active jobs first, then waiting, failed and completed. Newest changes first per group."`
}
