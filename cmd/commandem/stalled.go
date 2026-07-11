package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// StalledSession is one stuck Claude session surfaced by `commandem stalled`: a
// session that went quiet and may need a push. `owned` is the honest capability
// boundary -- commandem can nudge (auto-continue) a session it spawned, but an
// external raw-claude/IDE session is adopt/open only (it holds no stdin handle
// across the OS boundary).
type StalledSession struct {
	Project     string `json:"project"`
	Owned       bool   `json:"owned"`
	Role        string `json:"role"` // "waiting" (agent done, on you) | "assistant" | "user" (agent silent)
	Model       string `json:"model,omitempty"`
	IdleSeconds int    `json:"idle_seconds"`
	Idle        string `json:"idle"`
	SessionID   string `json:"session_id,omitempty"`
	Suggestion  string `json:"suggestion"`
}

func collectStalled(snap *snapshot.Snapshot, st *State, now time.Time) []StalledSession {
	out := []StalledSession{}
	for _, p := range snap.Projects {
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		if !rules.Stalled(p) {
			continue
		}
		var sess, role, model string
		role = "waiting"
		if p.Claude != nil {
			sess = p.Claude.OwnedSession // "" for an external session
			if !p.Claude.WaitingInput && p.Claude.LastRole != "" {
				role = p.Claude.LastRole
			}
			model = p.Claude.LastModel
		}
		d := rules.StallElapsed(p)
		out = append(out, StalledSession{
			Project:     p.Name,
			Owned:       sess != "",
			Role:        role,
			Model:       model,
			IdleSeconds: int(d.Seconds()),
			Idle:        formatDuration(d),
			SessionID:   sess,
			Suggestion:  rules.Suggest(p),
		})
	}
	return out
}

func cmdStalled(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	st, _ := loadState()
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	sessions := collectStalled(snap, st, time.Now())

	// An optional positional pattern scopes to one project.
	if len(args) > 0 {
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		scoped := make([]StalledSession, 0, len(sessions))
		for _, s := range sessions {
			if s.Project == p.Name {
				scoped = append(scoped, s)
			}
		}
		sessions = scoped
	}

	if jsonOut {
		return emitJSON(map[string]any{"stalled": sessions, "count": len(sessions)})
	}
	if len(sessions) == 0 {
		fmt.Println("No stalled sessions.")
		return 0
	}
	fmt.Printf("Stalled sessions (%d):\n\n", len(sessions))
	for _, s := range sessions {
		owner := "external"
		if s.Owned {
			owner = "owned"
		}
		fmt.Printf("  %-20s %-8s idle %-6s %s\n", s.Project, owner, s.Idle, s.Suggestion)
	}
	fmt.Println("\nNudge an owned one: `commandem nudge <project>`. Adopt an external one: `commandem chat <project>`.")
	return 0
}
