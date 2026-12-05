// Package isbn reads ISBNs as people and files write them.
package isbn

import "strings"

// Normalize gives an ISBN as 13 digits, or false when it is not a valid ISBN-10 or ISBN-13.
func Normalize(value string) (string, bool) {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == 'x' || r == 'X':
			b.WriteByte('X')
		case r == '-' || r == ' ':
		default:
			return "", false
		}
	}
	digits := b.String()
	switch len(digits) {
	case 10:
		sum := 0
		for i, r := range digits {
			v := int(r - '0')
			if r == 'X' {
				if i != 9 {
					return "", false
				}
				v = 10
			}
			sum += v * (10 - i)
		}
		if sum%11 != 0 {
			return "", false
		}
		body := "978" + digits[:9]
		return body + check13(body), true
	case 13:
		if strings.ContainsRune(digits, 'X') || (!strings.HasPrefix(digits, "978") && !strings.HasPrefix(digits, "979")) {
			return "", false
		}
		if check13(digits[:12]) != digits[12:] {
			return "", false
		}
		return digits, true
	}
	return "", false
}

func check13(body string) string {
	sum := 0
	for i, r := range body {
		v := int(r - '0')
		if i%2 == 1 {
			v *= 3
		}
		sum += v
	}
	return string(rune('0' + (10-sum%10)%10))
}
