package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
	// State is rules.SessionState: "waiting_on_agent" (you spoke, the agent
	// went silent) | "idle_after_reply" (the agent finished a step and
	// nothing moved). Additive; a non-claude row leaves it empty.
	State string `json:"state,omitempty"`
	// Source is which agent produced the session: "claude" (default, omitted for
	// back-compat) | "codex" | "gemini". A non-claude session is ALWAYS external
	// (adopt-only): commandem folds it into the ONE attention view but can't
	// nudge it (no owned stdin handle across the agent boundary).
	Source string `json:"source,omitempty"`
}

func collectStalled(snap *snapshot.Snapshot, st *State, now time.Time) []StalledSession {
	out := []StalledSession{}
	for _, p := range snap.Projects {
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		state := rules.SessionState(p, now)
		if state == rules.StateParked {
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
		if state == rules.StateIdleAfterReply {
			role = "assistant"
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
			State:       state,
		})
	}
	return out
}

// collectStalledAgents folds NON-CLAUDE agent sessions (codex, gemini) into the
// stalled view -- the "one attention view across agents" step of absorbing the
// vendor surfaces. Each corpus is indexed once with bounded reads, then each
// project's newest activity is looked up and flagged when it has gone quiet
// within the stall band. Always external (Owned=false): commandem can OPEN
// (adopt) it via `commandem chat --agent`, never nudge it. Best-effort: a read
// error or an unparseable session is skipped, never fatal.
func collectStalledAgents(snap *snapshot.Snapshot, st *State, now time.Time) []StalledSession {
	codexRoot, geminiRoot := stalledRoots()
	return collectStalledAgentsAt(snap, st, now, codexRoot, geminiRoot, filepath.WalkDir)
}

func collectStalledAgentsAt(snap *snapshot.Snapshot, st *State, now time.Time, codexRoot, geminiRoot string, walk func(string, fs.WalkDirFunc) error) []StalledSession {
	return collectStalledAgentsIndexed(snap, st, now, rules.MinStallWindow(),
		indexStalledCorpus(codexRoot, "codex", now, walk),
		indexStalledCorpus(geminiRoot, "gemini", now, walk))
}

func collectStalledAgentsIndexed(snap *snapshot.Snapshot, st *State, now time.Time, minIdle time.Duration, codexIndex, geminiIndex stalledIndex) []StalledSession {
	out := []StalledSession{}
	readers := []struct {
		name  string
		index stalledIndex
	}{{"codex", codexIndex}, {"gemini", geminiIndex}}
	for _, p := range snap.Projects {
		if p.WorkingDir == "" {
			continue
		}
		if muted, _ := isMuted(p, st, now); muted {
			continue
		}
		for _, r := range readers {
			latest, ok := r.index[filepath.Clean(p.WorkingDir)]
			if !ok {
				continue
			}
			newest, id := latest.Last, latest.ID
			idle := now.Sub(newest)
			if idle < minIdle || idle > stalledAgentMaxAge {
				continue
			}
			out = append(out, StalledSession{
				Project:     p.Name,
				Owned:       false,
				Role:        "idle",
				Source:      r.name,
				IdleSeconds: int(idle.Seconds()),
				Idle:        formatDuration(idle),
				SessionID:   id,
				Suggestion:  fmt.Sprintf("adopt with `commandem chat %s --agent %s`", p.Name, r.name),
			})
		}
	}
	return out
}

func cmdStalled(cmd *cobra.Command, args []string) int {
	scanStart := time.Now()
	jsonOut, _ := cmd.Flags().GetBool("json")
	if outcomes, _ := cmd.Flags().GetBool("outcomes"); outcomes {
		n, _ := cmd.Flags().GetInt("n")
		return printAutoContinueOutcomes(n, jsonOut)
	}
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	st, _ := loadState()
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()
	sessions := collectStalled(snap, st, now)
	// Fold in codex/gemini sessions (the cross-agent attention view). Appended
	// after the claude ones so owned/nudge-able sessions read first.
	sessions = append(sessions, collectStalledAgents(snap, st, now)...)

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
		return emitJSON(map[string]any{"stalled": sessions, "count": len(sessions), "scan_ms": time.Since(scanStart).Milliseconds()})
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
		agent := s.Source
		if agent == "" {
			agent = "claude"
		}
		// The two non-parked states read distinctly: one is waiting on the
		// AGENT, the other on nobody at all.
		state := s.State
		switch state {
		case rules.StateWaitingOnAgent:
			state = "agent silent"
		case rules.StateIdleAfterReply:
			state = "idle after reply"
		case "":
			state = "idle"
		}
		fmt.Printf("  %-20s %-7s %-8s %-16s idle %-6s %s\n", s.Project, agent, owner, state, s.Idle, s.Suggestion)
	}
	fmt.Println("\nNudge an owned one: `commandem nudge <project>`. Adopt an external one: `commandem chat <project>` (add `--agent codex|gemini` for those).")
	return 0
}

// printAutoContinueOutcomes is the READ side of the outcome instrument: the
// tail of every continuation commandem sent, so "did the nudge un-stick it or
// spend quota for nothing" is answerable from data rather than memory.
func printAutoContinueOutcomes(n int, jsonOut bool) int {
	if n <= 0 {
		n = 20
	}
	items := readAutoContinueOutcomes(n)
	if jsonOut {
		return emitJSON(map[string]any{"outcomes": items, "count": len(items)})
	}
	if len(items) == 0 {
		fmt.Println("No auto-continue outcomes recorded yet.")
		fmt.Println("They are written by `commandem nudge` and the app's auto-continue loop.")
		return 0
	}
	fmt.Printf("Auto-continue outcomes (%d most recent):\n\n", len(items))
	for _, o := range items {
		work := "dry"
		if o.TurnDidWorkBefore {
			work = "worked"
		}
		next := ""
		if o.NextTurn != nil {
			next = fmt.Sprintf(" -> %d tool use(s)", o.NextTurn.ToolUses)
		}
		halt := ""
		if o.HaltReason != "" {
			halt = " halt=" + o.HaltReason
		}
		fmt.Printf("  %-20s %-18s %-16s %-11s prev:%-6s %s%s%s\n",
			truncate(o.TS, 20), truncate(o.Project, 18), o.State, o.Kind, work, o.Decision, next, halt)
	}
	return 0
}
