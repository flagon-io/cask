package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

// ReleaseProfile stores reusable defaults without connection or copy permissions.
type ReleaseProfile struct {
	Name string `json:"name" minLength:"1" maxLength:"40"`
	acquisition.QualityLimits
}

type TagRoute struct {
	Tag     string `json:"tag" pattern:"^[a-z0-9][a-z0-9_-]{0,31}$"`
	Profile string `json:"profile" minLength:"1" maxLength:"40"`
}

type ProfileList struct {
	TagRoutes *[]TagRoute      `json:"tag_routes,omitempty" maxItems:"128" doc:"Exact Wanted tags mapped to saved profile names. Omit to keep routes to retained profiles. An empty list clears all routes."`
	Items     []ReleaseProfile `json:"items" maxItems:"16" nullable:"false"`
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
