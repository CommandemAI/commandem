package launch

import (
	"fmt"
	"strconv"
	"strings"
)

// ClaudeInvocationBudgetUSD mirrors agents.MaxBudgetUSD, the per-invocation
// backstop every spawned `claude` receives. It is a parameter, not an import,
// so this package stays pure; the cmd layer passes the real constant and a
// test pins them equal.
const ClaudeInvocationBudgetUSD = "5"

// LimitInput is what Limits needs to label enforcement truthfully. Agent is
// the RESOLVED agent for the run (never the raw flag); Sandbox is true only
// when the caller verified the kernel sandbox can really apply.
type LimitInput struct {
	Via          string
	Agent        string
	Sandbox      bool
	Worktree     bool
	MaxTurns     int
	MaxBudgetUSD float64
}

// Limits states each bound a launch runs under and the mechanism that
// enforces it. The labels were read off the code, per agent:
//
//   - claude: no OS sandbox unless autopilot --sandbox (internal/sandbox,
//     seatbelt). Without it the only floor is claude's --disallowedTools list
//     (agents.RiskyToolDenylist), which matches command NAMES and is
//     best-effort: a wrapped command can evade it.
//   - codex: `-s workspace-write` (agents.codexSandbox) is the agent's own
//     kernel sandbox. Unattended runs can never be raised to full access
//     (capUnattendedMode). It has no deny-by-name list.
//   - gemini: headless `-s` with yolo inside it (agents.geminiAgent). The
//     sandbox is gemini's own and, per the adapter comment, depends on it
//     being available; a failure to start errors rather than running bare.
//   - antigravity: the adapter passes --sandbox, but nothing in Commandem
//     says what that confines, so egress/writes/commands are unknown.
//   - goose: no sandbox of any kind; only a verifier gate (not carried by
//     launch) guards it.
//   - local: unattended turns are chat-only; no file or command tools are
//     offered, so there is nothing for a limit to enforce.
//   - anything else (api:, acp:, grok, an unrecognised name): unknown.
//
// The enqueue path stages a run that executes later through approve/runner:
// one agent invocation, claude acceptEdits under the same deny list, with the
// per-invocation budget backstop. It cannot carry a turn or budget cap.
func Limits(in LimitInput) []Limit {
	agent := strings.ToLower(strings.TrimSpace(in.Agent))
	out := agentBounds(agent, in)
	out = append(out, turnLimit(agent, in), budgetLimit(agent, in))
	return out
}

func agentBounds(agent string, in LimitInput) []Limit {
	mk := func(w, e, c Limit) []Limit {
		w.Name, e.Name, c.Name = LimitWrites, LimitEgress, LimitCommands
		return []Limit{w, e, c}
	}
	switch agent {
	case "claude":
		if in.Sandbox {
			return mk(
				Limit{Value: "run directory only", EnforcedBy: KernelSandbox,
					Note: "autopilot --sandbox applies one seatbelt profile; writes outside the run directory are refused by the kernel"},
				Limit{Value: "loopback model-API proxy only", EnforcedBy: KernelSandbox,
					Note: "the same profile; network egress other than the model-API proxy is refused by the kernel"},
				Limit{Value: "all tools auto-approved except the denied-by-name floor", EnforcedBy: DenyList,
					Note: "the deny list matches command names and is best-effort; a wrapped command can evade it. The sandbox still holds the filesystem and network"},
			)
		}
		writes := Limit{Value: "any path this user account can write", EnforcedBy: None,
			Note: "claude has no write boundary here. A worktree keeps your working tree untouched but does not stop writes elsewhere"}
		if in.Via == ViaEnqueue {
			writes.Note = "claude has no write boundary here. An approved run executes in an isolated worktree unless approved --in-place, which keeps your tree untouched but does not stop writes elsewhere; the runner may execute differently"
		} else if in.Worktree {
			writes.Note = "claude has no write boundary here. --worktree keeps your working tree untouched but does not stop writes elsewhere"
		}
		return mk(writes,
			Limit{Value: "git push, gh, curl, wget, ssh/scp/rsync, package publish and cloud CLIs refused by name", EnforcedBy: DenyList,
				Note: "best-effort: the list matches command names, so a wrapped command (git -C, sh -c) can evade it. It is not a boundary; --sandbox is"},
			Limit{Value: "tools auto-approved except the denied-by-name floor", EnforcedBy: DenyList,
				Note: "best-effort by name, as above"},
		)
	case "codex":
		note := "the adapter passes -s workspace-write; an unattended run is never raised to full access. This preview does not probe that the sandbox starts"
		return mk(
			Limit{Value: "workspace and git metadata only", EnforcedBy: AgentSandbox, Note: note},
			Limit{Value: "network blocked", EnforcedBy: AgentSandbox, Note: note},
			Limit{Value: "run inside codex's sandbox", EnforcedBy: AgentSandbox, Note: "no deny-by-name list applies to codex; its sandbox is the only floor"},
		)
	case "gemini":
		note := "the adapter passes -s with auto-approve inside it. The sandbox is gemini's own; if it cannot start the run errors rather than running unconfined. This preview does not probe it"
		return mk(
			Limit{Value: "confined by gemini's sandbox", EnforcedBy: AgentSandbox, Note: note},
			Limit{Value: "confined by gemini's sandbox", EnforcedBy: AgentSandbox, Note: note},
			Limit{Value: "run inside gemini's sandbox", EnforcedBy: AgentSandbox, Note: "no deny-by-name list applies to gemini"},
		)
	case "antigravity":
		note := "the adapter passes --sandbox, but Commandem has not verified what that confines"
		return mk(
			Limit{Value: "not verified", EnforcedBy: Unknown, Note: note},
			Limit{Value: "not verified", EnforcedBy: Unknown, Note: note},
			Limit{Value: "not verified", EnforcedBy: Unknown, Note: note},
		)
	case "goose":
		note := "goose has no sandbox and the deny list does not reach it; only a verifier gate guards it and launch does not carry one"
		return mk(
			Limit{Value: "anywhere", EnforcedBy: None, Note: note},
			Limit{Value: "unrestricted", EnforcedBy: None, Note: note},
			Limit{Value: "unrestricted", EnforcedBy: None, Note: note},
		)
	case "local":
		note := "nothing to enforce: unattended local-model turns are chat-only and offered no file or command tools"
		return mk(
			Limit{Value: "no write tools offered", EnforcedBy: None, Note: note},
			Limit{Value: "no network tools offered", EnforcedBy: None, Note: note},
			Limit{Value: "no command tools offered", EnforcedBy: None, Note: note},
		)
	}
	note := "Commandem has no enforcement mapping for this agent"
	if agent == "" {
		note = "the agent is not known until the run is dispatched"
	}
	return mk(
		Limit{Value: "not known", EnforcedBy: Unknown, Note: note},
		Limit{Value: "not known", EnforcedBy: Unknown, Note: note},
		Limit{Value: "not known", EnforcedBy: Unknown, Note: note},
	)
}

func turnLimit(agent string, in LimitInput) Limit {
	l := Limit{Name: LimitTurns}
	if in.Via == ViaEnqueue {
		l.Value = "one execution turn after approval"
		l.EnforcedBy = RunCap
		l.Note = "an approved run executes as a single agent invocation, after a read-only planning turn. The agent may take many tool steps inside it. enqueue cannot carry --max-turns"
		return l
	}
	turns := in.MaxTurns
	if turns <= 0 {
		turns = 25
		l.Value = "25 (default)"
	} else {
		l.Value = strconv.Itoa(turns)
	}
	l.EnforcedBy = RunCap
	l.Note = "checked between turns; one turn can contain many tool calls"
	return l
}

func budgetLimit(agent string, in LimitInput) Limit {
	l := Limit{Name: LimitBudget}
	if in.Via == ViaEnqueue {
		if agent == "claude" {
			l.Value = "$" + ClaudeInvocationBudgetUSD + " per claude invocation"
			l.EnforcedBy = RunCap
			l.Note = "claude's own --max-budget-usd backstop, applied by the claude CLI to the execution turn. It can overshoot, and cost can be missing on subscription accounts. enqueue cannot carry --max-budget-usd"
			return l
		}
		l.Value = "no cap passed"
		l.EnforcedBy = Unknown
		l.Note = "enqueue passes no budget to this agent; whether a cost is reported or capped depends on the adapter"
		return l
	}
	if in.MaxBudgetUSD <= 0 {
		l.Value = "uncapped"
		l.EnforcedBy = None
		l.Note = "--max-budget-usd 0 means no cost cap; only the turn cap applies"
		return l
	}
	l.Value = fmt.Sprintf("$%.2f", in.MaxBudgetUSD)
	if agent == "claude" {
		l.EnforcedBy = RunCap
		l.Note = "checked after each turn against the cost claude reports, so one turn can overshoot; cost can be missing on subscription accounts, in which case the cap cannot trip"
		return l
	}
	l.EnforcedBy = Unknown
	l.Note = "checked against the cost this agent's adapter reports, which can be missing (codex under a subscription reports none); the turn cap is then the only stop"
	return l
}
