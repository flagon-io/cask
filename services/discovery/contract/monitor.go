package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type Episode struct {
	Number  int    `json:"number"`
	Name    string `json:"name"`
	AirDate string `json:"air_date,omitempty"`
}
type Season struct {
	Number   int       `json:"number"`
	Episodes []Episode `json:"episodes" nullable:"false"`
}
type MonitorInput struct {
	Kind     string                `json:"kind" enum:"movie,series"`
	TMDBID   int                   `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Season   int                   `json:"season,omitempty" minimum:"0" maximum:"999"`
	Episodes []int                 `json:"episodes,omitempty" maxItems:"250"`
	Rule     acquisition.MovieRule `json:"rule"`
}
type Monitor struct {
	ID          string      `json:"id" format:"uuid"`
	Media       Media       `json:"media"`
	EpisodeName string      `json:"episode_name,omitempty"`
	Quality     string      `json:"quality"`
	Fulfillment Fulfillment `json:"fulfillment"`
}
type Monitors struct {
	Items []Monitor `json:"items" nullable:"false"`
	Total int       `json:"total"`
}
type MonitorAction struct {
	Action string `json:"action" enum:"pause,resume,retry,remove"`
}
type MonitorWrite struct {
	MonitorAction
	Revision int `json:"revision"`
}
type MonitorResult struct {
	Count int `json:"count"`
}
