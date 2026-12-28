package contract

// NamingSelection is descriptive only. No client-supplied destination is
// accepted by the importer, which resolves its own trusted metadata.
type NamingSelection struct {
	UseLinkedSeries  bool   `json:"use_linked_series,omitempty" doc:"Use the manually linked title-and-year series folder for episode imports. Requires a verified link and filenames without TMDB tags."`
	MovieEdition     string `json:"movie_edition,omitempty" enum:"theatrical,extended,directors_cut,final_cut,unrated" doc:"Require one explicit movie edition in both the release and the imported filename."`
	FilenameTemplate string `json:"filename_template,omitempty" maxLength:"96" doc:"Optional filename stem for monitored imports. Start with {title}, optionally use {year} and {id}, and end TV names with {episode}."`
	Kind             string `json:"kind" enum:"movie,series"`
	Title            string `json:"title" minLength:"1" maxLength:"250"`
	Year             string `json:"year" pattern:"^[12][0-9]{3}$"`
	TMDBID           int    `json:"tmdb_id" minimum:"1" maximum:"2147483647"`
	Season           int    `json:"season,omitempty" minimum:"0" maximum:"999"`
	Episodes         []int  `json:"episodes,omitempty" maxItems:"250"`
	Combined         bool   `json:"combined,omitempty"`
}

type NamingPreview struct {
	Directory string   `json:"directory" doc:"Directory relative to the library root."`
	Names     []string `json:"names" nullable:"false" doc:"Filename stems in episode order. The final extension depends on the imported video."`
}
