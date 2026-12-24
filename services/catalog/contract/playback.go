package contract

// File identifiers refer to a specific local file generation. Filesystem
// paths, media server credentials and other viewers' activity stay private.
type PlaybackTrack struct {
	ID         string            `json:"id"`
	Season     int               `json:"season,omitempty"`
	EpisodeEnd int               `json:"episode_end,omitempty" doc:"Inclusive last episode for a combined video"`
	Episode    int               `json:"episode,omitempty"`
	Container  string            `json:"container"`
	Bytes      int64             `json:"bytes"`
	Progress   *PlaybackProgress `json:"progress,omitempty"`
}
type PlaybackList struct {
	Tracks []PlaybackTrack `json:"tracks" nullable:"false"`
}
type PlaybackSubtitle struct {
	Embedded bool   `json:"embedded,omitempty" doc:"Text stream extracted on demand from this video"`
	ID       string `json:"id"`
	Language string `json:"language"`
	Variant  string `json:"variant,omitempty"`
	Format   string `json:"format"`
}
type SubtitleFile struct {
	VTT string `json:"vtt"`
}
type PlaybackFormat struct {
	Subtitles []PlaybackSubtitle `json:"subtitles,omitempty"`
	Video     string             `json:"video"`
	Audio     string             `json:"audio,omitempty"`
	MIME      string             `json:"mime"`
}
type PlaybackPosition struct {
	Seconds   float64 `json:"seconds" minimum:"0" maximum:"604800"`
	Duration  float64 `json:"duration" exclusiveMinimum:"0" maximum:"604800"`
	Completed bool    `json:"completed"`
}
type PlaybackProgress struct {
	PlaybackPosition
	UpdatedAt string `json:"updated_at" format:"date-time"`
	Revision  int64  `json:"revision"`
}
type PlaybackWrite struct {
	PlaybackPosition
	Revision int64 `json:"revision" minimum:"0" doc:"Use the last saved revision or zero for a new file."`
}
