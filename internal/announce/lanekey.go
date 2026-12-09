package announce

import "strings"

const laneKeyTabSegment = "tab:0"

// CanonicalLaneKey returns the unique-lane form of a tab preference key. A
// pane key (the project, or "<project>\x01secondary") is the namespace of that
// pane's first chat tab, so it reads as "<pane>\x01tab:0"; a key that already
// ends in a "tab:<N>" segment, a panel key such as "<project>\x01admiral", a
// hashed key and the empty key are returned unchanged. Both the raw form (the
// app joins segments with U+0001) and the one-line form ("|") are accepted and
// keep their own separator, so the old bare key and the new "tab:0" key always
// canonicalize to the same string. Never rename a stored key with this alone:
// storage keeps whatever the app wrote, and matching goes through
// SameLaneKey.
func CanonicalLaneKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" || strings.HasPrefix(key, "sha256:") {
		return key
	}
	sep := "\x01"
	if !strings.Contains(key, "\x01") && strings.Contains(key, "|") {
		sep = "|"
	}
	parts := strings.Split(key, sep)
	last := parts[len(parts)-1]
	if len(parts) > 1 && strings.HasPrefix(last, "tab:") {
		return key
	}
	for _, p := range parts[1:] {
		if p != "secondary" {
			return key
		}
	}
	return key + sep + laneKeyTabSegment
}

// SameLaneKey reports whether two preference keys name the same tab, reading
// an old bare pane key as that pane's tab 0.
func SameLaneKey(a, b string) bool {
	one := func(k string) string { return strings.ReplaceAll(CanonicalLaneKey(k), "\x01", "|") }
	return one(a) == one(b)
}
