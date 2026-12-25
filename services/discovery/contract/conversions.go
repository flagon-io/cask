package contract

type ConversionControl struct {
	Paused bool `json:"paused" doc:"Hold waiting conversions. Active conversions finish normally."`
}
type ConversionSettings struct {
	ConversionControl
	Revision int `json:"revision" minimum:"0"`
}
type ConversionProgress struct {
	Seconds  float64 `json:"seconds" minimum:"0" doc:"Media time processed so far."`
	Duration float64 `json:"duration,omitempty" doc:"Estimated input duration in seconds when known."`
	Speed    float64 `json:"speed,omitempty" doc:"Processing speed relative to real time."`
}
type ConversionItem struct {
	Progress  *ConversionProgress `json:"progress,omitempty"`
	Title     string              `json:"title"`
	Year      string              `json:"year"`
	Mode      string              `json:"mode" enum:"transcode,selective"`
	Status    string              `json:"status" enum:"waiting,importing,import_failed,imported"`
	Message   string              `json:"message"`
	UpdatedAt string              `json:"updated_at" format:"date-time"`
}
type ConversionQueue struct {
	ConversionSettings
	Active     int              `json:"active"`
	Waiting    int              `json:"waiting"`
	Failed     int              `json:"failed"`
	Completed  int              `json:"completed"`
	Serialized bool             `json:"serialized" doc:"Library writes are serialized to protect the free space reserve."`
	Items      []ConversionItem `json:"items" nullable:"false" maxItems:"50" doc:"Active jobs first, then waiting, failed and completed. Newest changes first per group."`
}
