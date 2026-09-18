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
		fmt.Printf("  %-20s %-7s %-8s idle %-6s %s\n", s.Project, agent, owner, s.Idle, s.Suggestion)
	}
	fmt.Println("\nNudge an owned one: `commandem nudge <project>`. Adopt an external one: `commandem chat <project>` (add `--agent codex|gemini` for those).")
	return 0
}
