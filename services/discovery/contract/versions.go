package contract

type FileVersion struct {
	ID       string `json:"id" doc:"Opaque version identifier bound to this monitor"`
	Quality  string `json:"quality"`
	Bytes    int64  `json:"bytes"`
	Score    int    `json:"score"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Format   string `json:"format"`
	Archived string `json:"archived,omitempty" format:"date-time"`
	Verified bool   `json:"verified" doc:"Recorded file identity still matches"`
}

type FileVersions struct {
	Revision int           `json:"revision"`
	Active   FileVersion   `json:"active"`
	Backups  []FileVersion `json:"backups" nullable:"false"`
	Adoption bool          `json:"adoption"`
}
type VersionAction struct {
	Action    string `json:"action" enum:"adopt,switch"`
	VersionID string `json:"version_id" minLength:"1" maxLength:"64"`
	Target    string `json:"target,omitempty" enum:"1080p,2160p" doc:"Adoption only. Must exceed the verified resolution."`
}
type VersionWrite struct {
	VersionAction
	Revision int `json:"revision"`
}
