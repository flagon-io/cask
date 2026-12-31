package contract

import (
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
)

// Profile values use language codes across both managers. Keep regional
// variants distinct because each has its own upstream condition.
func ValidOriginalLanguage(code string) bool {
	return medianame.ValidReleaseLanguage(code)
}

func (l QualityLimits) UsesOriginalLanguage() bool {
	return l.ReleaseLanguage == "original" || l.hasLanguage("original")
}

func (l QualityLimits) UsesLanguage() bool {
	return l.ReleaseLanguage != "" || l.hasLanguage("")
}

func (l QualityLimits) NeedsOriginalAudio() bool {
	for tag := range strings.SplitSeq(l.RequiredAudioLanguages, ",") {
		if strings.EqualFold(strings.Trim(tag, " "), "original") {
			return true
		}
	}
	return false
}

// ImportLanguages resolves the profile token before any file is published.
// Processing only receives concrete track tags. Never weaken a requirement
// when the metadata provider cannot identify the original language.
func (l QualityLimits) ImportLanguages(original string) (string, bool) {
	raw := l.RequiredAudioLanguages
	if len(raw) > 100 {
		return "", false
	}
	if !l.NeedsOriginalAudio() {
		return raw, medianame.ValidAudioLanguages(raw)
	}
	if !ValidOriginalLanguage(original) {
		return "", false
	}
	tags := strings.Split(raw, ",")
	for i, tag := range tags {
		if strings.EqualFold(strings.Trim(tag, " "), "original") {
			tags[i] = original
		}
	}
	resolved := strings.Join(tags, ",")
	return resolved, medianame.ValidAudioLanguages(resolved)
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
