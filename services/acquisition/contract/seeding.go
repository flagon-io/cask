package contract

// Only administrator-supplied origins belong in settings. Announce paths and
// query strings never leave the adapter.
type SeedingGoal struct {
	Origin  string  `json:"origin" minLength:"9" maxLength:"300" doc:"Exact HTTPS tracker origin without a path or credentials."`
	Hours   int     `json:"hours" minimum:"0" maximum:"8760" doc:"Minimum cumulative seeding hours. Zero omits the time requirement."`
	Ratio   float64 `json:"ratio" minimum:"0" maximum:"1000" doc:"Minimum share ratio. Zero omits the ratio requirement."`
	Protect bool    `json:"protect" doc:"Disable ratio stops and removal on creation of matching private torrents in Deluge."`
}

type SeedingRules struct {
	Goals []SeedingGoal `json:"goals" maxItems:"32"`
}
type SeedingSettings struct {
	SeedingRules
	Revision int `json:"revision" minimum:"0"`
}

type SeedingProgress struct {
	Status  string  `json:"status" enum:"pending,met,risk,unknown"`
	Hours   int     `json:"hours" minimum:"0"`
	Ratio   float64 `json:"ratio" minimum:"0"`
	Matches int     `json:"matches" minimum:"1" doc:"Count of matched origins. The highest configured minimum for each metric applies."`
}
