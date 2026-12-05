package guidefile

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// unwanted are control characters other than a line break, marks that turn text around, and the
// byte order mark, as in BookOrbit's reader.
func unwanted(r rune) bool {
	switch {
	case r <= 0x09, r >= 0x0b && r <= 0x1f, r >= 0x7f && r <= 0x9f:
		return true
	case r == 0x061c, r == 0x200e, r == 0x200f, r == 0x2028, r == 0x2029, r == 0xfeff:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// utf16Length counts as JavaScript does, so that limits mean the same on both sides.
func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xffff {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// cleanText is text as a page can show it, or false when it is empty or too long. JSON decoding
// turns a lone surrogate into U+FFFD, which BookOrbit drops instead, so it is dropped here too.
// Only prose keeps line breaks: in a name or a title one could fake rows wherever it is printed.
func cleanText(s string, max int, prose bool) (string, bool) {
	if utf16Length(s) > max*2 || !utf8.ValidString(s) {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
		case unwanted(r), r == '\n' && !prose:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	text := strings.TrimFunc(b.String(), unicode.IsSpace)
	if text == "" || utf16Length(text) > max {
		return "", false
	}
	return text, true
}

// cleanOpt is a single line of text.
func cleanOpt(s optString, max int) (string, bool) {
	if !s.ok {
		return "", false
	}
	return cleanText(s.v, max, false)
}

// cleanProse is text that may run over several lines: what a guide says.
func cleanProse(s optString, max int) (string, bool) {
	if !s.ok {
		return "", false
	}
	return cleanText(s.v, max, true)
}

var dayPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// dateOnly is a real day written as YYYY-MM-DD, or "".
func dateOnly(s optString) string {
	if !s.ok || !dayPattern.MatchString(s.v) {
		return ""
	}
	if _, err := time.Parse("2006-01-02", s.v); err != nil {
		return ""
	}
	return s.v
}
