package contract

type ManagerQualityOrder struct {
	SourceName   string   `json:"source_name"`
	Name         string   `json:"name"`
	QualityTiers []string `json:"quality_tiers" nullable:"false" doc:"Supported enabled groups in descending preference. Commas separate tied formats."`
	Resolutions  []string `json:"resolutions" nullable:"false"`
	Unsupported  int      `json:"unsupported" doc:"Enabled qualities omitted because Cask cannot match them."`
}

type ManagerQualityOrders struct {
	Items       []ManagerQualityOrder `json:"items" nullable:"false"`
	Unavailable int                   `json:"unavailable" doc:"Managers whose profiles could not be read safely."`
}
