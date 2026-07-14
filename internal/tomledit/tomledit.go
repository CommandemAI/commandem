// Package tomledit does SURGICAL, top-level key edits on a TOML file's raw
// lines: it rewrites only the keys that actually changed and leaves every other
// byte alone -- comments, blank lines, key order, and any key the caller's struct
// has never heard of.
//
// Why this exists rather than a struct re-encode: a canonical re-encode is a
// silent data-loss machine. It drops the user's comments (which is the whole
// reason a config is TOML and not JSON), it reorders keys, and -- worst -- it
// STRIPS any key the writing binary's struct doesn't know, so an older binary
// doing a read-modify-write quietly eats a newer binary's fields. That is not
// hypothetical: it ate a user's saved local-model choice.
//
// internal/registry has carried a private copy of this logic for the project
// manifest; internal/support (settings.toml) is the second consumer, which is
// the documented trigger to extract it. Leaf package: stdlib only, so the
// support package (which everything imports) can depend on it.
package tomledit

import (
	"strconv"
	"strings"
)

// Bound returns the index of the first line that ends the top-level key region
// (a table or array-of-tables header). Keys are only ever set/removed above it,
// so a `key = ...` inside a [section] is never mistaken for a top-level one.
func Bound(lines []string) int {
	for i, ln := range lines {
		if strings.HasPrefix(strings.TrimSpace(ln), "[") {
			return i
		}
	}
	return len(lines)
}

// isKeyLine reports whether a line assigns key, whether active or commented out.
// Commented lines count for SET (so we overwrite a template line in place rather
// than adding a duplicate) but not for REMOVE (a commented line is guidance, and
// deleting it would eat the template).
func isKeyLine(line, key string) bool {
	t := strings.TrimSpace(line)
	t = strings.TrimLeft(t, "#")
	t = strings.TrimSpace(t)
	return assignsKey(t, key)
}

func isActiveKeyLine(line, key string) bool {
	t := strings.TrimSpace(line)
	if strings.HasPrefix(t, "#") {
		return false
	}
	return assignsKey(t, key)
}

func assignsKey(t, key string) bool {
	if !strings.HasPrefix(t, key) {
		return false
	}
	rest := strings.TrimSpace(t[len(key):])
	return strings.HasPrefix(rest, "=")
}

// SetKey sets key to the already-encoded value, in place if it exists (keeping
// its position, and thus any comment above it), else appending it to the end of
// the top-level region.
func SetKey(lines []string, key, encoded string) []string {
	bound := Bound(lines)
	for i := 0; i < bound; i++ {
		if isKeyLine(lines[i], key) {
			lines[i] = key + " = " + encoded
			return lines
		}
	}
	at := bound
	// Append after the last non-blank line of the region, so we don't wedge the
	// key into the trailing blank line before a [section].
	for at > 0 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, key+" = "+encoded)
	out = append(out, lines[at:]...)
	return out
}

// RemoveKey deletes the first ACTIVE assignment of key in the top-level region.
// A commented-out line with the same key is left in place as template guidance.
func RemoveKey(lines []string, key string) []string {
	bound := Bound(lines)
	for i := 0; i < bound; i++ {
		if isActiveKeyLine(lines[i], key) {
			return append(lines[:i:i], lines[i+1:]...)
		}
	}
	return lines
}

// EncString renders a TOML basic string.
func EncString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}

// EncInt renders a TOML integer.
func EncInt(n int) string { return strconv.Itoa(n) }
