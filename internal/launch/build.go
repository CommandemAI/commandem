package launch

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/registry"
)

// MissionGoal turns a Mission into the bounded, redacted Goal a launch hands
// over. Done and skipped tasks are listed with their status but are not work
// to do; the agent text built from them (TaskText) leaves them out.
func MissionGoal(m registry.Mission) Goal {
	g := Goal{
		Title: Clean(m.Title, MaxTitleRunes),
		Note:  Clean(m.Note, MaxNoteRunes),
		Tasks: []Task{},
	}
	for i, t := range m.Tasks {
		if i >= MaxTasks {
			g.TasksOmitted = len(m.Tasks) - MaxTasks
			break
		}
		g.Tasks = append(g.Tasks, Task{Title: Clean(t.Title, MaxTitleRunes), Status: t.TaskState()})
	}
	return g
}

// TaskText is the one-string task the delegate receives. It is built from the
// already-cleaned Goal, so what the reader saw is what is sent.
func TaskText(g Goal) string {
	var b strings.Builder
	b.WriteString(g.Title)
	if g.Note != "" {
		b.WriteString("\n\n")
		b.WriteString(g.Note)
	}
	var open, ask []string
	for _, t := range g.Tasks {
		switch t.Status {
		case "pending":
			open = append(open, t.Title)
		case "ask":
			ask = append(ask, t.Title)
		}
	}
	if len(open) > 0 {
		b.WriteString("\n\nOpen tasks:")
		for _, t := range open {
			b.WriteString("\n- " + t)
		}
	}
	if len(ask) > 0 {
		b.WriteString("\n\nStop and ask the user for direction before doing these:")
		for _, t := range ask {
			b.WriteString("\n- " + t)
		}
	}
	if g.TasksOmitted > 0 {
		fmt.Fprintf(&b, "\n\n(%d further tasks omitted from this brief.)", g.TasksOmitted)
	}
	return b.String()
}
