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

type QualityProfiles struct {
	Revision int `json:"revision" minimum:"0"`
	ProfileList
}
