package contract

import "github.com/flagon-io/cask/pkg/medianame"

// Profile values use language codes across both managers. Keep regional
// variants distinct because each has its own upstream condition.
func ValidOriginalLanguage(code string) bool {
	return medianame.ValidReleaseLanguage(code)
}

func (l QualityLimits) UsesOriginalLanguage() bool {
	return l.hasLanguage("original")
}

func (l QualityLimits) UsesLanguage() bool {
	return l.hasLanguage("")
}

func (l QualityLimits) hasLanguage(code string) bool {
	for _, f := range l.Formats {
		for _, c := range f.Conditions {
			if c.Kind == "language" && (code == "" || c.Value == code) {
				return true
			}
		}
	}
	return false
}
