package contract

// LocalImportSource is always relative to the configured imports subfolder.
// SourceKey binds a reviewed file without accepting a caller-supplied path.
type LocalImportSource struct {
	Problem    string   `json:"problem,omitempty" doc:"Why this video cannot be selected until the folder is corrected and rescanned."`
	Parts      []string `json:"parts,omitempty" maxItems:"12" doc:"Ordered names of the files in a complete split movie."`
	LastStatus string   `json:"last_status,omitempty" enum:"queued,importing,imported,failed"`
	SourceKey  string   `json:"source_key" pattern:"^[a-f0-9]{64}$"`
	Name       string   `json:"name"`
	Size       int64    `json:"size"`
	Season     int      `json:"season"`
	Episode    int      `json:"episode"`
	EpisodeEnd int      `json:"episode_end,omitempty" minimum:"2" maximum:"9999" doc:"Inclusive final episode of a combined file, only when explicitly labelled."`
}
type LocalImportFiles struct {
	Shared bool                `json:"shared"`
	Files  []LocalImportSource `json:"files" nullable:"false"`
}
type LocalImportChoice struct {
	PartCount    int    `json:"part_count,omitempty" minimum:"2" maximum:"12" doc:"Confirm all discs in a numbered movie set."`
	MovieEdition string `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated"`
	SourceKey    string `json:"source_key" pattern:"^[a-f0-9]{64}$"`
	Kind         string `json:"kind" enum:"movie,series"`
	TMDBID       int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Season       int    `json:"season" minimum:"0" maximum:"999"`
	Episode      int    `json:"episode" minimum:"0" maximum:"9999"`
	EpisodeEnd   int    `json:"episode_end,omitempty" minimum:"2" maximum:"9999" doc:"Inclusive final episode of a combined file, only when explicitly labelled."`
}
type LocalImportMatchInput struct {
	SourceKeys []string `json:"source_keys" nullable:"false" minItems:"1" maxItems:"24" uniqueItems:"true"`
}
type LocalImportSuggestion struct {
	SourceKey    string             `json:"source_key"`
	Choice       *LocalImportChoice `json:"choice,omitempty"`
	Title        string             `json:"title,omitempty"`
	Year         string             `json:"year,omitempty"`
	EpisodeTitle string             `json:"episode_title,omitempty"`
	Reason       string             `json:"reason,omitempty"`
}
type LocalImportMatches struct {
	Items []LocalImportSuggestion `json:"items" nullable:"false"`
}
type LocalImportSelection struct {
	Choices []LocalImportChoice `json:"choices" nullable:"false" minItems:"1" maxItems:"24"`
}
type LocalImportWrite struct {
	LocalImportSelection
	ReviewKey string `json:"review_key" pattern:"^[a-f0-9]{64}$"`
	Confirm   bool   `json:"confirm"`
}
type LocalImportDisc struct {
	Name        string `json:"name"`
	Destination string `json:"destination"`
	Size        int64  `json:"size"`
}
type LocalImportPreview struct {
	Parts        []LocalImportDisc `json:"parts,omitempty" maxItems:"12"`
	Name         string            `json:"name"`
	Destination  string            `json:"destination"`
	EpisodeTitle string            `json:"episode_title,omitempty"`
	Quality      string            `json:"quality"`
	Size         int64             `json:"size"`
}
type LocalImportReview struct {
	ReviewKey string               `json:"review_key"`
	Shared    bool                 `json:"shared"`
	Items     []LocalImportPreview `json:"items" nullable:"false"`
}
type LocalImportJob struct {
	LocalImportPreview
	ID        string `json:"id" format:"uuid"`
	Status    string `json:"status" enum:"queued,importing,imported,failed"`
	Message   string `json:"message"`
	UpdatedAt string `json:"updated_at" format:"date-time"`
}
type LocalImportJobs struct {
	Items []LocalImportJob `json:"items" nullable:"false"`
}
