package util

import "strings"

// MaskAccount returns an account or card number masked to its last 4 digits,
// in the form "XXXX-1234". Spaces, dashes and mask characters (x, X, *) in s
// are ignored. A value that is already masked is returned unchanged.
//
// If s contains no digits, "" is returned. If s contains fewer than 4 digits,
// those digits are kept after the "XXXX-" prefix.
func MaskAccount(s string) string {
	var digits strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= '0' && c <= '9' {
			digits.WriteByte(c)
		}
	}
	d := digits.String()
	if d == "" {
		return ""
	}
	if len(d) > 4 {
		d = d[len(d)-4:]
	}
	return "XXXX-" + d
}
