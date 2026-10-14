package activity

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// KindDirectiveSync is the activity-feed kind for a directive-sync
// decision. It is deliberately NEVER a notification: under the
// `directive_sync` preference's "auto" mode, an applied sync is recorded
// here (informational only); under (owner request) the owner sees one real
// notification instead (see cmd/commandem/directivesync.go) and nothing is
// appended here until the owner (or a later auto run) actually applies.
const KindDirectiveSync = "directive_sync"

// directiveSyncLine is one line of directive_sync.jsonl, appended by
// cmd/commandem/directivesync.go's "auto" mode via store.AppendLine --
// the same append-only pattern deploys.jsonl/receipts.jsonl use elsewhere
// in this package's sources.
type directiveSyncLine struct {
	TS          string   `json:"ts"`
	Outcome     string   `json:"outcome"` // "auto_applied"
	Projects    []string `json:"projects"`
	ContentHash string   `json:"content_hash"`
}

// directiveSyncEvents reads directive_sync.jsonl directly (best-effort: a
// missing file -- the common case, since most ticks have nothing to log --
// is an empty result, never an error, mirroring deployEvents).
func directiveSyncEvents() []Event {
	data, err := os.ReadFile(support.Path("directive_sync.jsonl"))
	if err != nil {
		return nil
	}
	var out []Event
	for _, line := range store.SplitLines(data) {
		var d directiveSyncLine
		if json.Unmarshal(line, &d) != nil {
			continue
		}
		ts, ok := parseTS(d.TS)
		if !ok {
			continue
		}
		ok2 := d.Outcome == "auto_applied"
		title := "directive sync applied to " + strings.Join(d.Projects, ", ")
		if !ok2 {
			title = "directive sync: " + d.Outcome
		}
		out = append(out, Event{
			ID:      "directive_sync:" + d.ContentHash + ":" + d.TS,
			Kind:    KindDirectiveSync,
			Project: "",
			TS:      ts,
			Title:   truncate(title, 200),
			OK:      &ok2,
		})
	}
	return out
}
