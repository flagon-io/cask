package contract

// MovieRule pins one source and one client to their exact saved configuration.
type MovieRule struct {
	SourceBinding string `json:"source_binding" pattern:"^[a-f0-9]{64}$"`
	ClientBinding string `json:"client_binding" pattern:"^[a-f0-9]{64}$"`
	QualityLimits
	CopyToLibrary bool `json:"copy_to_library"`
}

// QualityLimits is a snapshot. A profile never grants a source, client or import permission.
type QualityLimits struct {
	ScoreWeb      int `json:"score_web,omitempty" minimum:"-1000" maximum:"1000" doc:"WEB points"`
	ScoreBluray   int `json:"score_bluray,omitempty" minimum:"-1000" maximum:"1000" doc:"Blu-ray points"`
	ScoreRemux    int `json:"score_remux,omitempty" minimum:"-1000" maximum:"1000" doc:"Remux points"`
	ScoreHdr      int `json:"score_hdr,omitempty" minimum:"-1000" maximum:"1000" doc:"HDR points"`
	ScoreDv       int `json:"score_dv,omitempty" minimum:"-1000" maximum:"1000" doc:"Dolby Vision points"`
	ScoreAtmos    int `json:"score_atmos,omitempty" minimum:"-1000" maximum:"1000" doc:"Atmos points"`
	ScoreLossless int `json:"score_lossless,omitempty" minimum:"-1000" maximum:"1000" doc:"Lossless audio points"`
	ScoreRepack   int `json:"score_repack,omitempty" minimum:"-1000" maximum:"1000" doc:"Proper / repack points"`
	ScoreHevc     int `json:"score_hevc,omitempty" minimum:"-1000" maximum:"1000" doc:"HEVC points"`
	ScoreAv1      int `json:"score_av1,omitempty" minimum:"-1000" maximum:"1000" doc:"AV1 points"`
	ScoreMinimum  int `json:"score_minimum,omitempty" minimum:"-1000" maximum:"1000" doc:"Minimum score points"`

	Quality     string `json:"quality" enum:"720p,1080p,2160p"`
	MinSeeders  int    `json:"min_seeders" minimum:"1" maximum:"10000"`
	MinMiB      int    `json:"min_mib" minimum:"1" maximum:"524288"`
	MaxGiB      int    `json:"max_gib" minimum:"1" maximum:"512"`
	RequireTMDB bool   `json:"require_tmdb"`
	Fallback    string `json:"fallback,omitempty" enum:"720p,1080p,2160p" doc:"Second choice when no eligible preferred release exists"`
	LastChoice  string `json:"last_choice,omitempty" enum:"720p,1080p,2160p" doc:"Third choice, requires a distinct fallback"`
	Codec       string `json:"codec,omitempty" enum:"h264,h265,av1" doc:"Require an unambiguous codec label in the release title"`
}

func (l QualityLimits) Rank(quality string) int {
	if quality != "" {
		switch quality {
		case l.Quality:
			return 0
		case l.Fallback:
			return 1
		case l.LastChoice:
			return 2
		}
	}
	return -1
}

func (l QualityLimits) Valid() bool {
	resolution := func(q string) bool { return q == "720p" || q == "1080p" || q == "2160p" }
	for _, n := range []int{l.ScoreWeb, l.ScoreBluray, l.ScoreRemux, l.ScoreHdr, l.ScoreDv, l.ScoreAtmos, l.ScoreLossless, l.ScoreRepack, l.ScoreHevc, l.ScoreAv1, l.ScoreMinimum} {
		if n < -1000 || n > 1000 {
			return false
		}
	}
	return resolution(l.Quality) &&
		(l.Fallback == "" || resolution(l.Fallback) && l.Fallback != l.Quality) &&
		(l.LastChoice == "" || l.Fallback != "" && resolution(l.LastChoice) && l.LastChoice != l.Quality && l.LastChoice != l.Fallback) &&
		(l.Codec == "" || l.Codec == "h264" || l.Codec == "h265" || l.Codec == "av1") &&
		l.MinSeeders >= 1 && l.MinSeeders <= 10000 && l.MinMiB >= 1 && l.MaxGiB >= 1 && l.MaxGiB <= 512 && l.MinMiB <= 1024*l.MaxGiB
}

type MovieEndpoint struct {
	Protocol string `json:"protocol,omitempty"`
	Name     string `json:"name"`
	Binding  string `json:"binding"`
}
type MovieEndpoints struct {
	Sources []MovieEndpoint `json:"sources" nullable:"false"`
	Clients []MovieEndpoint `json:"clients" nullable:"false"`
}
