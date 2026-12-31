package catalog

import (
	"encoding/json"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
)

// The managers assign different IDs even to common languages. Preserve
// the manager's identity until after the numeric ID has been resolved.
var managerLanguages = map[string]map[int]string{
	"radarr": {
		-2: "original", 0: "und",
		1: "en", 2: "fr", 3: "es", 4: "de", 5: "it", 6: "da",
		7: "nl", 8: "ja", 9: "is", 10: "zh", 11: "ru", 12: "pl",
		13: "vi", 14: "sv", 15: "no", 16: "fi", 17: "tr", 18: "pt",
		19: "nl-be", 20: "el", 21: "ko", 22: "hu", 23: "he", 24: "lt",
		25: "cs", 26: "hi", 27: "ro", 28: "th", 29: "bg", 30: "pt-br",
		31: "ar", 32: "uk", 33: "fa", 34: "bn", 35: "sk", 36: "lv",
		37: "es-419", 38: "ca", 39: "hr", 40: "sr", 41: "bs", 42: "et",
		43: "ta", 44: "id", 45: "te", 46: "mk", 47: "sl", 48: "ml",
		49: "kn", 50: "sq", 51: "af", 52: "mr", 53: "tl", 54: "ur",
		55: "rm", 56: "mn", 57: "ka", 58: "ga", 59: "gu", 60: "pa",
	},
	"sonarr": {
		-2: "original", 0: "und",
		1: "en", 2: "fr", 3: "es", 4: "de", 5: "it", 6: "da",
		7: "nl", 8: "ja", 9: "is", 10: "zh", 11: "ru", 12: "pl",
		13: "vi", 14: "sv", 15: "no", 16: "fi", 17: "tr", 18: "pt",
		19: "nl-be", 20: "el", 21: "ko", 22: "hu", 23: "he", 24: "lt",
		25: "cs", 26: "ar", 27: "hi", 28: "bg", 29: "ml", 30: "uk",
		31: "sk", 32: "th", 33: "pt-br", 34: "es-419", 35: "ro", 36: "lv",
		37: "fa", 38: "ca", 39: "hr", 40: "sr", 41: "bs", 42: "et",
		43: "ta", 44: "id", 45: "mk", 46: "sl", 47: "az", 48: "uz",
		49: "ms", 50: "ur", 51: "rm", 52: "ka", 53: "ga",
	},
}

// Map by ID only. The display name can be localized, stale or private.
func radarrProfileLanguage(raw json.RawMessage) string {
	var language struct{ ID *int }
	if json.Unmarshal(raw, &language) != nil || language.ID == nil || *language.ID == 0 {
		return ""
	}
	if *language.ID == -1 {
		return "any"
	}
	return managerLanguages["radarr"][*language.ID]
}

type managerField struct {
	Name  string
	Value json.RawMessage
}

func languageCondition(manager string, fields []managerField, c *acquisition.FormatCondition) bool {
	var id *int
	var except *bool
	for _, field := range fields {
		switch field.Name {
		case "value":
			if id != nil || json.Unmarshal(field.Value, &id) != nil || id == nil {
				return false
			}
		case "exceptLanguage":
			if except != nil || json.Unmarshal(field.Value, &except) != nil || except == nil {
				return false
			}
		default:
			return false
		}
	}
	if id == nil {
		return false
	}
	c.Kind = "language"
	c.Value = managerLanguages[manager][*id]
	c.ExceptLanguage = except != nil && *except
	return c.Valid()
}
