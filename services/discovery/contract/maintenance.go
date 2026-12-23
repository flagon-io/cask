package contract

type CheckSchedule struct {
	Frequency string `json:"frequency" enum:"manual,daily,weekly"`
	Hour      int    `json:"hour" minimum:"0" maximum:"23" doc:"UTC hour, 0 when manual"`
	Weekday   int    `json:"weekday" minimum:"0" maximum:"6" doc:"Sunday is 0. Use 0 unless weekly."`
}

type ScheduleWrite struct {
	CheckSchedule
	Revision int `json:"revision"`
}

type FileChecks struct {
	Schedule CheckSchedule `json:"schedule"`
	Revision int           `json:"revision"`
	Next     string        `json:"next,omitempty" format:"date-time"`
	Last     string        `json:"last,omitempty" format:"date-time"`
	Report   *FileReport   `json:"report,omitempty"`
	Problem  string        `json:"problem,omitempty"`
	Running  bool          `json:"running,omitempty"`
}

type MonitorTarget struct {
	ID       string `json:"id" format:"uuid"`
	Revision int    `json:"revision" minimum:"1"`
}

type MonitorBatch struct {
	Action  string          `json:"action" enum:"pause,resume,search,poll,restore"`
	Targets []MonitorTarget `json:"targets" nullable:"false" minItems:"1" maxItems:"100" doc:"Distinct monitor IDs and the revisions reviewed by the administrator. One stale or ineligible target rejects the entire change."`
}
