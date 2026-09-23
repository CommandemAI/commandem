package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	continuationpkg "github.com/CommandemAI/commandem/internal/continuation"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// defaultNudge keeps a stalled session moving WITHOUT fabricating a decision on
// your behalf: it asks the agent to continue, and to surface a blocker rather
// than guessing. A substantive answer to an agent's question is deliberately
// NOT auto-generated -- pass an explicit message (or use `commandem suggest
// --reply` to pick one) when you want to actually answer.
const defaultNudge = "Please continue where you left off. If you were blocked or waiting on a decision from me, say concisely what you need to proceed rather than guessing."

// lastChatSession is the claude session id commandem's chat proxy last ran for a
// project (recorded only when a real user turn was sent), or "" if none.
func lastChatSession(projectName string) string {
	as, err := agents.LoadStore()
	if err != nil || as == nil {
		return ""
	}
	if st := as.Get(projectName); st != nil {
		return st.LastChatSession
	}
	return ""
}

// cmdNudge auto-continues a STALLED session that commandem OWNS: it resumes the
// session id and sends a bounded continuation, reusing the autopilot
// guardrails (the RiskyToolDenylist floor + per-turn quota flock via RunTurn,
// the `commandem kill` stop sentinel, turn/budget caps). It REFUSES an external
// session -- commandem holds no stdin handle across the OS boundary and claude
// won't --resume a live-held session, so external sessions are adopt-only
// (`commandem chat`). This is the one new autonomy: OFF by default (nothing nudges
// unless you run it), confirm-once unless --yes, one-shot unless --watch.
func cmdNudge(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem nudge <pattern> [\"message\"]")
		return 2
	}
	yes, _ := cmd.Flags().GetBool("yes")
	useLLM, _ := cmd.Flags().GetBool("llm")
	watch, _ := cmd.Flags().GetBool("watch")
	maxTurns, _ := cmd.Flags().GetInt("max-turns")
	maxBudget, _ := cmd.Flags().GetFloat64("max-budget-usd")
	model, _ := cmd.Flags().GetString("model")
	effort, _ := cmd.Flags().GetString("effort")
	accountName, _ := cmd.Flags().GetString("account")

	cfg, code := resolveConfig(args[0])
	if code != 0 {
		return code
	}
	selected, err := resolveDispatchAccount("claude", accountName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 2
	}

	// Ownership gate: commandem can nudge only a session it can resume by id (its
	// last chat here IS the newest transcript). External / absent -> adopt-only.
	owned := claude.OwnedSessionIDAt(selected.Home, cfg.WorkingDir, lastChatSession(cfg.Name))
	if owned == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: no polaris-owned session to nudge in %s -- it's external (raw claude / an IDE) or absent.\n"+
				"Adopt or interact with it via `commandem chat %s`.\n", cfg.Name, cfg.Name)
		return 1
	}

	// An explicit message overrides the composed continuation.
	continuation := strings.TrimSpace(strings.Join(args[1:], " "))
	kindLabel := ""
	if continuation == "" {
		// STATE-AWARE continuation (parity with the app's auto-continue): read
		// the session's tail (seek-read, sessions run 100MB+), carry the
		// standing goal, classify the agent's last reply. Falls back to the
		// legacy generic line if the transcript is unreadable.
		continuation = defaultNudge
		if p, ok := claude.SessionPathAt(selected.Home, cfg.WorkingDir, owned); ok {
			turns := claude.TailTurns(p, 40)
			goal, lastAssistant := "", ""
			for i := len(turns) - 1; i >= 0; i-- {
				tn := turns[i]
				// The goal is the last REAL human message. Transcripts carry
				// tool results as user-role turns rendered as "[tool_result]"
				// placeholders (the live preview surfaced exactly that as the
				// "standing request"), and auto-continue markers start "⟳" --
				// skip both.
				if goal == "" && tn.Role == "user" && !strings.HasPrefix(tn.Text, "⟳") &&
					!(strings.HasPrefix(tn.Text, "[") && strings.HasSuffix(strings.TrimSpace(tn.Text), "]")) {
					goal = tn.Text
				}
				if lastAssistant == "" && tn.Role == "assistant" {
					lastAssistant = tn.Text
				}
			}
			if goal != "" || lastAssistant != "" {
				kind, composed := continuationpkg.Compose(goal, lastAssistant)
				if useLLM {
					// Opt-in FREE-ONLY generation (the suggest --reply
					// doctrine: a per-invocation nicety must never silently
					// spend cloud quota). The deterministic composition is
					// both the prompt scaffold and the fallback.
					if gen := llmContinuation(goal, lastAssistant); gen != "" {
						composed = gen
						kind = continuationpkg.Kind("llm")
					}
				}
				continuation = composed
				kindLabel = " [" + kind.Label() + "]"
			}
		}
	}

	if maxTurns < 1 {
		maxTurns = 1
	}
	turns := 1
	if watch {
		turns = maxTurns
	}

	if !yes {
		fmt.Printf("Nudge %s (resume session %s)?%s\n  message: %s\n",
			cfg.Name, shortID(owned), kindLabel, truncate(continuation, 100))
		if watch {
			fmt.Printf("  mode: --watch, up to %d turns, budget $%.0f (`commandem kill` stops it)\n",
				turns, maxBudget)
		}
		fmt.Print("Continue? [y/N] ")
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 0
		}
	}

	ctx := context.Background()
	memLimit := resolveMemLimit(cfg)
	resumeID := owned
	task := continuation
	var totalCost float64
	sent := 0
	for i := 0; i < turns; i++ {
		if agents.StopRequested() {
			fmt.Println("commandem: stopped (`commandem kill`).")
			break
		}
		if maxBudget > 0 && totalCost >= maxBudget {
			fmt.Printf("commandem: budget cap $%.2f reached after %d turn(s).\n", maxBudget, sent)
			break
		}
		// RunTurn applies the RiskyToolDenylist floor + the per-turn single-flight
		// quota flock; allowWeb=false and a nil allowlist keep the full floor.
		result, session, cost, err := agents.RunTurnWithAccount(
			ctx, cfg.WorkingDir, task, "bypassPermissions", model, effort, resumeID, memLimit, false, nil, selected.Name, selected.Home)
		totalCost += cost
		if err != nil {
			if strings.Contains(err.Error(), "No conversation found") {
				fmt.Fprintf(os.Stderr,
					"commandem: session %s is live-held (an active chat?), so it can't be resumed to nudge.\n"+
						"Interact with it directly via `commandem chat %s`.\n", shortID(owned), cfg.Name)
				if sent == 0 {
					return 1
				}
				break
			}
			fmt.Fprintf(os.Stderr, "commandem: nudge turn failed: %v\n", err)
			if sent == 0 {
				return 1
			}
			break
		}
		sent++
		fmt.Printf("commandem: nudged %s (turn %d) -- %s\n", cfg.Name, sent, oneLine(truncate(result, 200)))
		resumeID = session
		if autopilot.ContainsSentinel(result) {
			fmt.Println("commandem: agent signaled done.")
			break
		}
		task = "Please continue." // keep subsequent --watch turns moving
	}
	fmt.Printf("commandem: nudged %s %d turn(s), cost ~$%.4f.\n", cfg.Name, sent, totalCost)
	return 0
}

// llmContinuation asks a FREE provider (on-device apple / local server) for a
// 1-2 sentence targeted continuation. "" on any failure or when only paid
// providers are available -- the deterministic composition then stands.
func llmContinuation(goal, lastAssistant string) string {
	prov, ok := freeProvider()
	if !ok {
		fmt.Fprintln(os.Stderr, "commandem: --llm: no free provider (apple/local) available; using the composed prompt")
		return ""
	}
	tail := continuationpkg.Tail(lastAssistant)
	prompt := "You write the next instruction for a coding agent mid-task. " +
		"The user's standing request: " + goal + "\n" +
		"The agent's last reply (tail): " + tail + "\n" +
		"Write ONE short instruction (1-2 sentences) telling the agent the most useful next action. " +
		"Never invent decisions the user must make; if the agent is blocked on the user, tell it to state concisely what it needs. " +
		"Reply with just the instruction."
	out, err := prov.Query(prompt, 300) // short instruction; small output cap
	out = strings.TrimSpace(out)
	if err != nil || out == "" || len(out) > 600 {
		return ""
	}
	return out
}
