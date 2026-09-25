package agents

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/injectscan"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// injectionWatchEntry is one line of injection_watch.jsonl -- a flagged hit
// from the free, deterministic prompt-injection screen over content flowing
// into an unattended run (tool results, A2A peer messages; board notes
// converge here too since they re-enter a run only via an MCP tool result).
// Mirrors policy_audit.jsonl's append pattern (chatperm.go's appendAudit).
//
// DETECTION AND LOGGING ONLY: this never blocks a turn, denies a tool call,
// or spends cloud quota running a model, and it grants no new enforcement
// authority -- RiskyToolDenylist/CapBroker remain the sole enforcement
// backstop. The frozen labelled corpus in contract/injection_watch_corpus.json
// now pins the known-marker accuracy floor. It does not license semantic or
// adaptive-attack claims: hits remain advisory log evidence only (mission 561).
type injectionWatchEntry struct {
	TS       string `json:"ts"`
	Project  string `json:"project"`
	Source   string `json:"source"`   // "tool_result" | "a2a"
	Rule     string `json:"rule"`     // injectscan.Finding.Rule
	Severity string `json:"severity"` // "low" | "high"
	Excerpt  string `json:"excerpt"`
}

// ScreenForInjection runs injectscan's deterministic, regex-based detector
// (the same one that already screens GitHub issue/PR ingestion) over
// content flowing into an unattended run and logs each hit. Fire-and-forget:
// it never blocks or errors the caller's turn.
func ScreenForInjection(project, source, text string) {
	for _, f := range injectscan.Scan(text) {
		e := injectionWatchEntry{
			TS:       time.Now().UTC().Format(time.RFC3339),
			Project:  project,
			Source:   source,
			Rule:     f.Rule,
			Severity: f.Severity.String(),
			Excerpt:  f.Excerpt,
		}
		b, err := json.Marshal(e)
		if err != nil {
			continue
		}
		_ = store.AppendLine(support.Path("injection_watch.jsonl"), b, 0o600)
	}
}
