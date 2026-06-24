package main

import "github.com/example-org/private-repo/internal/strutil"

// truncate cuts a string to at most n runes, appending "..." when it trims.
// Rune-safe (strutil.Ellipsis) so a multi-byte rune is never split into invalid
// UTF-8. A small shared display helper (still used by the approvals printer).
func truncate(s string, n int) string {
	return strutil.Ellipsis(s, n)
}
