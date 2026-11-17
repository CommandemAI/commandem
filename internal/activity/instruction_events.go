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
	var out []Event
	for _, e := range instructions.ReadEvents(instructions.DefaultPaths()) {
		if len(visible) > 0 && !visible[e.Project] {
			continue
		}
		out = append(out, Event{ID: e.ID, Kind: KindInstructionChange, Project: e.Project, TS: e.TS,
			Title: truncate(e.Title, 200), Detail: e.Detail})
	}
	return out
}
