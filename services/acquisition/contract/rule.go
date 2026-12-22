package contract

// MovieRule pins one source and one client to their exact saved configuration.
type MovieRule struct {
	SourceBinding string `json:"source_binding" pattern:"^[a-f0-9]{64}$"`
	ClientBinding string `json:"client_binding" pattern:"^[a-f0-9]{64}$"`
	Quality       string `json:"quality" enum:"720p,1080p,2160p"`
	MinSeeders    int    `json:"min_seeders" minimum:"1" maximum:"10000"`
	MinMiB        int    `json:"min_mib" minimum:"1" maximum:"524288"`
	MaxGiB        int    `json:"max_gib" minimum:"1" maximum:"512"`
	RequireTMDB   bool   `json:"require_tmdb"`
	CopyToLibrary bool   `json:"copy_to_library"`
}
type MovieEndpoint struct {
	Name    string `json:"name"`
	Binding string `json:"binding"`
}
type MovieEndpoints struct {
	Sources []MovieEndpoint `json:"sources" nullable:"false"`
	Clients []MovieEndpoint `json:"clients" nullable:"false"`
}
