package launch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// sections are the independently hashed parts of a Launch, in wire order.
// The revision carries one short digest per section so that a refused
// --execute can name WHAT changed even though a preview writes nothing and
// the earlier facts are gone.
var sections = []string{"target", "goal", "done_means", "limits", "who", "policy", "notes", "argv"}

const (
	partHex    = 6  // hex chars kept per section digest
	overallHex = 16 // hex chars kept of the overall digest
)

func sectionValues(l Launch) []any {
	return []any{
		struct {
			SchemaVersion int
			Project       string
			MissionRef    string
			Via           string
			Launchable    bool
			BlockedReason string
		}{l.SchemaVersion, l.Project, l.MissionRef, l.Via, l.Launchable, l.BlockedReason},
		l.Goal, l.DoneMeans, l.Limits, l.Who, l.Policy, l.Notes, l.Argv,
	}
}

func digests(l Launch) []string {
	vals := sectionValues(l)
	out := make([]string, len(vals))
	for i, v := range vals {
		b, _ := json.Marshal(v)
		sum := sha256.Sum256(b)
		out[i] = hex.EncodeToString(sum[:])
	}
	return out
}

// Revision is a sha256-derived token over every fact in the preview (all but
// the revision itself): the first 16 hex of the sha256 of the section
// digests, a dash, then a 6-hex digest per section in wire order. Any change
// to any authorized fact changes it. History is deliberately EXCLUDED: it is
// context, not something the person authorized, and on a busy fleet a run
// finishing between preview and execute would force constant re-previews,
// which teaches people to click through.
func Revision(l Launch) string {
	ds := digests(l)
	overall := sha256.Sum256([]byte(strings.Join(ds, "")))
	var b strings.Builder
	b.WriteString(hex.EncodeToString(overall[:])[:overallHex])
	b.WriteByte('-')
	for _, d := range ds {
		b.WriteString(d[:partHex])
	}
	return b.String()
}

// Stamp sets l.Revision from l's facts.
func (l *Launch) Stamp() { l.Revision = Revision(*l) }

// CheckRevision compares a revision from an earlier preview with the current
// facts. It returns nil when they match. On mismatch the error names the
// sections that differ; a malformed token is reported as such.
func CheckRevision(expected string, current Launch) error {
	expected = strings.TrimSpace(expected)
	want := overallHex + 1 + partHex*len(sections)
	if len(expected) != want || expected[overallHex] != '-' {
		return fmt.Errorf("--revision %q is not a revision from `commandem launch` (expected %d characters); run a preview and pass the revision it prints", expected, want)
	}
	if expected == Revision(current) {
		return nil
	}
	parts := expected[overallHex+1:]
	cur := digests(current)
	var changed []string
	for i, name := range sections {
		if parts[i*partHex:(i+1)*partHex] != cur[i][:partHex] {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		changed = []string{"revision token"}
	}
	return fmt.Errorf("the launch changed since the preview you reviewed: %s differ(s). Re-run the preview, read it again, and pass its new --revision", strings.Join(changed, ", "))
}
