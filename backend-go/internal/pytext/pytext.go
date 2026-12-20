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

// Int is Python's int(s) for the text a time or a count is typed as: surrounding whitespace, an optional sign, ASCII
// digits with single underscores between them ("0_7" is 7). ok is false where Python raises ValueError (or the number
// doesn't fit an int). Digits of other scripts, which Python also reads, are not supported.
func Int(s string) (n int, ok bool) {
	s = Strip(s)
	sign := 1
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	if s == "" || s[0] == '_' || s[len(s)-1] == '_' {
		return 0, false
	}
	previousUnderscore := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '_':
			if previousUnderscore {
				return 0, false
			}
			previousUnderscore = true
		case c >= '0' && c <= '9':
			previousUnderscore = false
			n = n*10 + int(c-'0')
			if n > 1<<40 {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return sign * n, true
}

// HourMinute is `hour, minute = map(int, text.split(":"))`: two whole numbers around one colon. ok is false where Python
// raises ValueError (no or more than one colon, or text that is no number). The range is for the caller to check.
func HourMinute(s string) (hour, minute int, ok bool) {
	h, m, found := strings.Cut(s, ":")
	if !found || strings.Contains(m, ":") {
		return 0, 0, false
	}
	hour, okH := Int(h)
	minute, okM := Int(m)
	return hour, minute, okH && okM
}
