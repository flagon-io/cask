package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

// ReleaseProfile stores reusable defaults without connection or copy permissions.
type ReleaseProfile struct {
	Name string `json:"name" minLength:"1" maxLength:"40"`
	acquisition.QualityLimits
}

type ProfileList struct {
	Items []ReleaseProfile `json:"items" maxItems:"16" nullable:"false"`
}

// ProfileVersion captures one replaced or removed profile, never client permissions.
type ProfileVersion struct {
	Revision   int            `json:"revision" minimum:"1"`
	ArchivedAt string         `json:"archived_at" format:"date-time"`
	Deleted    bool           `json:"deleted"`
	Profile    ReleaseProfile `json:"profile"`
}

type QualityProfiles struct {
	History  []ProfileVersion `json:"history,omitempty" maxItems:"20" doc:"Most recent replaced and deleted profiles, newest first."`
	Revision int              `json:"revision" minimum:"0"`
	ProfileList
}

// ProfilePack deliberately omits installation-specific permissions, bindings,
// history and revision. Imports are reviewed against the local revision.
type ProfilePack struct {
	Format string           `json:"format" enum:"cask.quality.v1"`
	Items  []ReleaseProfile `json:"items" minItems:"1" maxItems:"16" nullable:"false"`
}
type ReviewedProfile struct {
	Profile  ReleaseProfile `json:"profile"`
	Existing string         `json:"existing,omitempty" doc:"Exact local name if a case-insensitive name matches."`
}
type ProfileReview struct {
	Revision int               `json:"revision"`
	Items    []ReviewedProfile `json:"items" nullable:"false"`
}
