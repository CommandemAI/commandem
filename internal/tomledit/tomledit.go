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
	"sort"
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

// --- section-scoped editing ------------------------------------------------
//
// The top-level helpers above deliberately stop at the first [section]. These
// extend the same surgical discipline INTO one named [section] -- for the
// manifest's [policy] table -- still touching only the lines that change.

// SectionBounds locates [name]'s body: start = the line AFTER the header,
// end = the first line that opens another section ("[" prefix) or begins a
// managed block (managedPrefix, e.g. "# >>>"), or len(lines). found=false if
// the header is absent.
func SectionBounds(lines []string, name, managedPrefix string) (start, end int, found bool) {
	header := "[" + name + "]"
	for i, l := range lines {
		if trimmed := strings.TrimSpace(l); trimmed == header || (strings.HasPrefix(trimmed, header) && strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(trimmed, header)), "#")) {
			start = i + 1
			end = len(lines)
			for j := start; j < len(lines); j++ {
				t := strings.TrimSpace(lines[j])
				if strings.HasPrefix(t, "[") ||
					(managedPrefix != "" && strings.HasPrefix(t, managedPrefix)) {
					end = j
					break
				}
			}
			return start, end, true
		}
	}
	return 0, 0, false
}

// SetKeyInSection sets key inside [section], creating the section if absent.
// A new section is inserted BEFORE the first managedPrefix line (so it never
// lands inside a managed block) else appended at EOF.
func SetKeyInSection(lines []string, section, key, encoded, managedPrefix string) []string {
	start, end, found := SectionBounds(lines, section, managedPrefix)
	if !found {
		at := len(lines)
		if managedPrefix != "" {
			for i, l := range lines {
				if strings.HasPrefix(strings.TrimSpace(l), managedPrefix) {
					at = i
					break
				}
			}
		}
		ins := []string{"", "[" + section + "]", key + " = " + encoded}
		out := make([]string, 0, len(lines)+len(ins))
		out = append(out, lines[:at]...)
		out = append(out, ins...)
		out = append(out, lines[at:]...)
		return out
	}
	for i := start; i < end; i++ {
		if isKeyLine(lines[i], key) {
			lines[i] = key + " = " + encoded
			return lines
		}
	}
	// Append after the last non-blank line of the section body.
	at := end
	for at > start && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:at]...)
	out = append(out, key+" = "+encoded)
	out = append(out, lines[at:]...)
	return out
}

// RemoveKeyInSection deletes the first ACTIVE assignment of key inside
// [section]; if that leaves the section body empty, the header goes too.
func RemoveKeyInSection(lines []string, section, key, managedPrefix string) []string {
	start, end, found := SectionBounds(lines, section, managedPrefix)
	if !found {
		return lines
	}
	for i := start; i < end; i++ {
		if isActiveKeyLine(lines[i], key) {
			lines = append(lines[:i:i], lines[i+1:]...)
			end--
			break
		}
	}
	// Empty body (only blanks/comments-free)? Drop the header line too.
	empty := true
	for j := start; j < end; j++ {
		if strings.TrimSpace(lines[j]) != "" {
			empty = false
			break
		}
	}
	if empty {
		// remove trailing blanks of the body then the header
		lines = append(lines[:start-1:start-1], lines[end:]...)
	}
	return lines
}

// SetStringMapInSection updates only changed string entries in a table.
// Sorting makes new entries deterministic; keys outside the maps are untouched.
func SetStringMapInSection(lines []string, section string, want, have map[string]string, managedPrefix string) []string {
	keys := make(map[string]bool)
	for key := range want {
		keys[key] = true
	}
	for key := range have {
		keys[key] = true
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		value, present := want[key]
		previous, existed := have[key]
		if present == existed && value == previous {
			continue
		}
		if !present {
			lines = RemoveKeyInSection(lines, section, key, managedPrefix)
		} else {
			encoded := EncString(value)
			start, end, found := SectionBounds(lines, section, managedPrefix)
			if found {
				for _, line := range lines[start:end] {
					if isActiveKeyLine(line, key) {
						encoded += stringValueComment(line)
						break
					}
				}
			}
			lines = SetKeyInSection(lines, section, key, encoded, managedPrefix)
		}
	}
	return lines
}

// SetIntMapInSection is the numeric counterpart to SetStringMapInSection.
// It edits only known entries so future keys and comments remain intact.
func SetIntMapInSection(lines []string, section string, want, have map[string]int, managedPrefix string) []string {
	keys := make(map[string]struct{}, len(want)+len(have))
	for key := range want {
		keys[key] = struct{}{}
	}
	for key := range have {
		keys[key] = struct{}{}
	}
	ordered := make([]string, 0, len(keys))
	for key := range keys {
		ordered = append(ordered, key)
	}
	sort.Strings(ordered)
	for _, key := range ordered {
		wantValue, wantOK := want[key]
		haveValue, haveOK := have[key]
		if wantOK && haveOK && wantValue == haveValue {
			continue
		}
		if !wantOK {
			lines = RemoveKeyInSection(lines, section, key, managedPrefix)
			continue
		}
		lines = SetKeyInSection(lines, section, key, strconv.Itoa(wantValue), managedPrefix)
	}
	return lines
}

// stringValueComment keeps an inline comment when replacing a string binding.
// Hashes inside basic/literal strings are part of the model, not comments.
func stringValueComment(line string) string {
	var quote rune
	escaped := false
	for i, c := range line {
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && c == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '#' {
			start := i
			for start > 0 && (line[start-1] == ' ' || line[start-1] == '\t') {
				start--
			}
			return line[start:]
		}
	}
	return ""
}
