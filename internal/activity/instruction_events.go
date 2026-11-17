package activity

import (
	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/registry"
)

// instructionChangeEvents turns recorded instruction-file changes into Log
// rows for the given projects. The diff rides in Detail only, already redacted
// and capped; Significance stays empty so the row carries no badge.
func instructionChangeEvents(configs []registry.ProjectConfig) []Event {
	visible := map[string]bool{}
	for _, c := range configs {
		visible[c.Name] = true
	}
	pending := map[string]bool{}
	for _, e := range instructions.Pending(instructions.DefaultPaths()) {
		pending[e.ID] = true
	}
	var out []Event
	for _, e := range instructions.ReadEvents(instructions.DefaultPaths()) {
		if len(visible) > 0 && !visible[e.Project] {
			continue
		}
		ev := Event{ID: e.ID, Kind: KindInstructionChange, Project: e.Project, TS: e.TS,
			Title: truncate(e.Title, 200), Detail: e.Detail, NeedsReview: pending[e.ID]}
		if e.Change == "untrusted_clone" {
			ev.TrustFile = e.File
		}
		out = append(out, ev)
	}
	return out
}
