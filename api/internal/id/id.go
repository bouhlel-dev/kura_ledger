// Package id generates Kura resource ids.
//
// Ids follow AIP-122: lowercase letters, digits and hyphens, starting with a
// letter. They embed a ULID payload, so lexicographic order matches creation
// order and pagination can use a keyset on the id alone.
package id

import (
	"strings"

	"github.com/oklog/ulid/v2"
)

// New returns a fresh id with a human-readable type prefix, e.g. "tr-01j8z...".
func New(prefix string) string {
	return prefix + "-" + strings.ToLower(ulid.Make().String())
}

// Valid reports whether s is an acceptable client-supplied resource id.
func Valid(s string) bool {
	return ValidWithin(s, 63)
}

// ValidWithin is Valid with an explicit maximum length.
func ValidWithin(s string, max int) bool {
	if len(s) < 2 || len(s) > max {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '-':
		default:
			return false
		}
	}
	if s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	return s[0] >= 'a' && s[0] <= 'z'
}
