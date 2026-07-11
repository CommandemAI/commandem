// Package strutil holds the rune-safe string helpers commandem uses wherever
// user/agent text (commit messages, transcripts, check output, lessons,
// non-English project names) is truncated or title-cased for display or
// storage. A naive s[:n] / s[:1] splits a multi-byte rune and emits invalid
// UTF-8 -- which then corrupts a prompt, a JSON field, or a stored memory
// entry. These operate on runes so the result is always valid UTF-8.
//
// Leaf package (stdlib only), so cmd/commandem AND every internal package can
// share one implementation (the audit's L3 finding was one instance of this
// class; this is the systemic fix).
package strutil

import "unicode"

// TruncRunes returns at most the first n runes of s, never splitting a rune.
// n <= 0 yields "". Equivalent to s[:n] for ASCII, but UTF-8-safe for any input.
func TruncRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	// Fast path: byte length <= n implies rune count <= n (each rune is >= 1
	// byte), so no allocation needed.
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// Ellipsis truncates s to at most n runes, appending "..." only when it had to
// cut. The rune-safe replacement for the common `s[:n] + "..."` idiom.
func Ellipsis(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}

// TitleFirst upper-cases the first rune of s. The rune-safe replacement for
// `strings.ToUpper(s[:1]) + s[1:]`, which corrupts a multi-byte leading rune.
func TitleFirst(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}
