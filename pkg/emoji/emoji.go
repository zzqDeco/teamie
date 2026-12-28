// Package emoji validates fully-qualified Unicode Emoji 17.0 sequences using
// only the Go standard library and the pinned offline Unicode data table.
package emoji

import (
	"slices"
	"unicode/utf8"
)

// IsFullyQualified reports whether s is a single fully-qualified Unicode Emoji sequence.
func IsFullyQualified(s string) bool {
	if s == "" || len(s) > 64 || !utf8.ValidString(s) {
		return false
	}
	_, ok := slices.BinarySearch(sequences, s)
	return ok
}
