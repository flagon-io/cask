package medianame

import (
	"strings"
	"unicode"
)

// Words normalizes punctuation and case for both feed and release matching.
func Words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}
