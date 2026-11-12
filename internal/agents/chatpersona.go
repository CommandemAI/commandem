package agents

import "strings"

// ChatPersona is an agent definition applied to ONE interactive chat tab
// (Mission m-c34c201d). It is delivered at process start through two existing
// claude flags, so no new transport exists:
//
//	--append-system-prompt <System>   the definition's instructions
//	--tools <Tools>                   the definition's built-in tool limit
//
// A persona change therefore takes effect on the NEXT turn: the desktop
// client restarts the claude process with `--resume <same session>` (history
// kept) and the new flags. Nothing runs, and nothing is spent, until the user
// sends that next turn. The fleet policy wall (--disallowedTools) is built
// independently and is never loosened by a persona.
//
// Honest scope: claude only. The resume-per-turn adapters (codex, gemini,
// local) have no equivalent flag seam here, so a persona there changes only the
// tab Role. The system prompt is appended to claude's own, never replaced.
type ChatPersona struct {
	Slug   string
	Name   string
	Role   string
	System string
	Tools  []string
}

// personaMaxSystemBytes bounds the appended prompt: it rides argv, and a
// runaway definition must fail loudly rather than blow ARG_MAX mid-spawn.
const personaMaxSystemBytes = 32 * 1024

// personaArgs renders the argv additions for a persona, nil when there is none
// (the exact prior argv). Pure, so the contract is unit-tested.
func personaArgs(p *ChatPersona) []string {
	if p == nil {
		return nil
	}
	var a []string
	if sys := strings.TrimSpace(p.System); sys != "" {
		if len(sys) > personaMaxSystemBytes {
			sys = sys[:personaMaxSystemBytes]
		}
		a = append(a, "--append-system-prompt", sys)
	}
	if len(p.Tools) > 0 {
		a = append(a, "--tools", strings.Join(p.Tools, ","))
	}
	return a
}
