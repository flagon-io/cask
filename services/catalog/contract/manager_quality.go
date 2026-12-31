package contract

// A missing pattern is a review item and must never be applied as a rule.
type ManagerFormat struct {
	Name    string `json:"name"`
	Points  int    `json:"points"`
	Pattern string `json:"pattern,omitempty" doc:"Case-insensitive Go expression for the normalized release suffix. Test locally before saving."`
	Issue   string `json:"issue,omitempty" enum:"unavailable,identity,unsupported,expression,score" doc:"Why the scored format needs manual review."`
}

type ManagerQualityOrder struct {
	Formats        []ManagerFormat `json:"formats,omitempty" doc:"Nonzero release scores with proposed rules or review reasons."`
	FormatsOmitted int             `json:"formats_omitted,omitempty" doc:"Additional scored formats beyond the preview limit."`
	MinimumScore   int             `json:"minimum_score,omitempty" doc:"Source minimum release score."`
	UpgradeGain    int             `json:"upgrade_gain,omitempty" doc:"Source minimum upgrade score gain."`
	UpgradeScore   int             `json:"upgrade_score,omitempty" doc:"Source score cutoff for upgrades. Informational only."`
	QualityCutoff  int             `json:"quality_cutoff,omitempty" doc:"Position of the manager cutoff when it maps to a supported enabled group."`
	SourceName     string          `json:"source_name"`
	Name           string          `json:"name"`
	QualityTiers   []string        `json:"quality_tiers" nullable:"false" doc:"Supported enabled groups in descending preference. Commas separate tied formats."`
	Resolutions    []string        `json:"resolutions" nullable:"false"`
	Unsupported    int             `json:"unsupported" doc:"Enabled qualities omitted because Cask cannot match them."`
}

type ManagerQualityOrders struct {
	Items       []ManagerQualityOrder `json:"items" nullable:"false"`
	Unavailable int                   `json:"unavailable" doc:"Managers whose profiles could not be read safely."`
}
