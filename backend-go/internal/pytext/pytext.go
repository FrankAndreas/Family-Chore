// Package pytext has Python's string operations the rules rely on, which the Python backend had: names are compared
// as Python's str.casefold() and str.strip() make them, and Go's own differ in places.
package pytext

import (
	"strings"
	"unicode"

	"golang.org/x/text/cases"
)

// isSpace is Python's whitespace: Go's unicode.IsSpace lacks the separators U+001C..U+001F.
func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// Strip is Python's str.strip(): Python's whitespace trimmed from both ends.
func Strip(s string) string { return strings.TrimFunc(s, isSpace) }

// Casefold is Python's str.casefold(): full case folding, so "Strauß" and "STRAUSS" are one name. A cases.Caser keeps
// state, so each call has its own.
func Casefold(s string) string { return cases.Fold().String(s) }
