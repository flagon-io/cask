package medianame

import "regexp"

var commentaryLabel = regexp.MustCompile(`\b(?:commentar(?:y|ies)|audio ?kommentar|commentaires? audio|comentarios? del director)\b`)

// Commentary identifies explicit labels, independent of codec and language.
func Commentary(title, handler string) bool {
	return commentaryLabel.MatchString(Words(title)) || commentaryLabel.MatchString(Words(handler))
}
