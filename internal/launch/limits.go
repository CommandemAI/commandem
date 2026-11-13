package launch

import (
	"fmt"
	"strconv"
	"strings"
)

// ClaudeInvocationBudgetUSD mirrors agents.MaxBudgetUSD, the per-invocation
// backstop every spawned `claude` receives. It is a parameter, not an import,
// so this package stays pure; a test pins it equal to the real constant and
// to what claudeArgs actually emits.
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
	// RunCapUSD is enqueue's per-run cap (0 = none): a cost cap across every
	// turn of the staged run, replacing the per-invocation backstop.
	RunCapUSD float64
	// Policy is the effective policy (derived from what claudeArgs emits).
	Policy Policy
	// FallbackAgents are limits.failover agent links, in order.
	FallbackAgents []string
	// CodexExtraRoots is COMMANDEM_CODEX_WRITABLE_ROOTS when set.
	CodexExtraRoots string
	// TurnTimeout is the per-turn wall-clock cap, formatted ("20m0s").
	TurnTimeout string
}

// Limits states each bound a launch runs under and the mechanism that
// enforces it. The labels were read off the code, per agent, and the tests in
// launch_test.go tie them to what the adapters really produce:
//
//   - claude: no OS sandbox unless autopilot --sandbox (internal/sandbox,
//     seatbelt). Without it the only floor is claude's --disallowedTools list,
//     built from the project's effective policy (floor minus unsafe_allow
//     lifts, plus user denies, ask folded to deny). It matches command NAMES
//     and is best-effort: a wrapped command can evade it.
//   - codex: `-s workspace-write` (with /tmp and $TMPDIR excluded) is the agent's own sandbox; an unattended
//     run can never be raised to full access. Network blocking rests on
//     codex's default and the user's codex config.
//   - gemini: headless `-s` with auto-approve inside it; gemini's own sandbox.
//   - antigravity: the adapter passes --sandbox; what it confines is unverified.
//   - goose: no sandbox. local: chat-only. Anything else: unknown.
//
// The enqueue path stages a run that executes later through approve/runner:
// one agent invocation after a read-only planning turn, claude in
// acceptEdits, with no turn cap of its own.
func Limits(in LimitInput) []Limit {
	agent := strings.ToLower(strings.TrimSpace(in.Agent))
	out := agentBounds(agent, in)
	for i := range out {
		out[i].Note += failoverSuffix(out[i], in)
	}
	return append(out, turnLimit(agent, in), budgetLimit(agent, in))
}

// failoverSuffix says what changes if limits.failover moves the run to
// another agent mid-flight: that agent's limits apply instead.
func failoverSuffix(l Limit, in LimitInput) string {
	var parts []string
	seen := map[string]bool{}
	for _, fb := range in.FallbackAgents {
		fb = strings.ToLower(strings.TrimSpace(fb))
		if fb == "" || seen[fb] || fb == strings.ToLower(strings.TrimSpace(in.Agent)) {
			continue
		}
		seen[fb] = true
		for _, b := range agentBounds(fb, in) {
			if b.Name == l.Name {
				parts = append(parts, fmt.Sprintf("%s: %s", fb, b.EnforcedBy))
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return ". limits.failover can switch this run to another agent mid-flight, and that agent's limits apply instead (" + strings.Join(parts, "; ") + ")"
}

func agentBounds(agent string, in LimitInput) []Limit {
	mk := func(w, e, c Limit) []Limit {
		w.Name, e.Name, c.Name = LimitWrites, LimitEgress, LimitCommands
		return []Limit{w, e, c}
	}
	switch agent {
	case "claude":
		return claudeBounds(in, mk)
	case "codex":
		note := "the adapter passes -s workspace-write with /tmp and $TMPDIR excluded; an unattended run is never raised to full access. Git metadata is limited to a linked worktree's own gitdir, the object store and refs/heads (other branches' refs stay writable). This preview does not probe that the sandbox starts"
		writes := Limit{Value: "workspace and git metadata only", EnforcedBy: AgentSandbox, Note: note}
		if in.CodexExtraRoots != "" {
			writes.Value = "workspace, git metadata and extra roots"
			writes.Note += ". COMMANDEM_CODEX_WRITABLE_ROOTS is set, so these extra directories are also writable: " + Clean(in.CodexExtraRoots, 300)
		}
		return mk(
			writes,
			Limit{Value: "network blocked by codex's default", EnforcedBy: AgentSandbox,
				Note: "this rests on codex's default sandbox behaviour; your codex configuration can change it, and Commandem does not pin it. " + note},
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
		note := "goose has no sandbox and the deny list does not reach it; only a verifier gate guards it"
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

func claudeBounds(in LimitInput, mk func(w, e, c Limit) []Limit) []Limit {
	policyTail := ""
	if len(in.Policy.Lifted) > 0 {
		policyTail += ". Your policy LIFTS: " + strings.Join(in.Policy.Lifted, ", ") + " (these are permitted, not refused)"
	}
	if in.Policy.FloorMode == "disclosed" {
		policyTail += ". floor_mode is disclosed, so the owner's policy may lift hard-floor entries too"
	}
	addedTail := ""
	if len(in.Policy.Added) > 0 {
		addedTail = ". Your policy also denies: " + strings.Join(in.Policy.Added, ", ")
	}
	egress := "git push, gh, curl, wget, ssh/scp/rsync, package publish and cloud CLIs refused by name"
	if len(in.Policy.Lifted) > 0 {
		egress = "the default floor refused by name, except what your policy lifts"
	}
	commandsValue := "every tool auto-approved except the denied-by-name floor"
	commandsNote := "claude runs in bypassPermissions, which skips its permission prompts; the deny list is best-effort by name"
	if in.Via == ViaEnqueue {
		commandsValue = "file edits auto-accepted; other tools depend on your Claude settings"
		commandsNote = "an approved run executes in acceptEdits, not bypassPermissions: edits are accepted, and whether other tools run depends on the allow rules in your Claude settings. If the agent ESCALATEs, the worker resume runs in bypassPermissions (roleWorkerTurn), which skips prompts for that turn. Only a human-approved run does this: runner --auto-execute passes a stored default mode through unchanged, and a headless turn in default cannot edit. The deny list is best-effort by name"
	}
	commands := Limit{Value: commandsValue, EnforcedBy: DenyList, Note: commandsNote + addedTail}
	if in.Sandbox {
		return mk(
			Limit{Value: "run directory only", EnforcedBy: KernelSandbox,
				Note: "autopilot --sandbox applies one seatbelt profile that covers the agent's directly spawned tools; writes outside the run directory are refused by the kernel for those tools. It does not cover claude's own detached transcript helper (docs/known-limitations.md)"},
			Limit{Value: "loopback model-API proxy only", EnforcedBy: KernelSandbox,
				Note: "the same profile and the same scope: egress other than the model-API proxy is refused by the kernel for directly spawned tools, not for claude's detached transcript helper"},
			commands,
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
		Limit{Value: egress, EnforcedBy: DenyList,
			Note: "best-effort: the list is built from your effective policy and matches command names, so a wrapped command (git -C, sh -c) can evade it. It is not a boundary; --sandbox is" + policyTail},
		commands,
	)
}

func turnLimit(agent string, in LimitInput) Limit {
	l := Limit{Name: LimitTurns}
	if in.Via == ViaEnqueue {
		timeout := in.TurnTimeout
		if timeout == "" {
			timeout = "a fixed"
		}
		backstop := "$" + ClaudeInvocationBudgetUSD + " per-invocation backstop"
		if in.RunCapUSD > 0 {
			backstop = fmt.Sprintf("$%.2f run cost cap", in.RunCapUSD)
		}
		bound := backstop + " and the " + timeout + " per-turn timeout"
		if agent != "claude" {
			bound = "the " + timeout + " per-turn timeout (claude's $" + ClaudeInvocationBudgetUSD + " backstop does not apply to this agent)"
		}
		l.Value = "no turn cap"
		l.EnforcedBy = None
		l.Note = "enqueue carries no --max-turns (its budget cap is separate) and an approved run is one execution turn after a read-only planning turn, but that is a shape, not a cap. In practice it is bounded by the " + bound + "; ESCALATE, quota and context-review resumes can start further turns"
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
	if in.Via == ViaEnqueue && in.RunCapUSD > 0 {
		l.Value = fmt.Sprintf("$%.2f per run", in.RunCapUSD)
		if agent == "claude" {
			l.EnforcedBy = RunCap
			l.Note = "stops at this total; if a turn reports no cost (or dies before its result) the run stops, so the bound is the known spend plus at most one turn's remaining budget (claude's own per-turn cap). The run stops with reason budget and needs attention. A capped run stops rather than failing over to another agent. Quota waiting may resume after a refusal that explicitly reports zero cost; absent cost remains unreported and stops the next turn. It counts agent turns only (plan, execute, ESCALATE and resumes); the runner and approve paths make no other model calls, and commands a gate or verify check runs are not counted. Cost is what claude reports, so one turn can overshoot; the $" + ClaudeInvocationBudgetUSD + " per-invocation backstop no longer applies to this run, since the cap is lower"
			return l
		}
		l.EnforcedBy = Unknown
		l.Note = "this cap is charged to the cost the agent reports, which " + agent + " does not track yet, so enqueue refuses the flag for it: the cap would be inert"
		return l
	}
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

// FallbackAgents extracts the agent names from limits.failover links such as
// "agent:codex" or "agent:gemini@work". Other link kinds keep the agent.
func FallbackAgents(links []string) []string {
	var out []string
	for _, raw := range links {
		kind, value, _ := strings.Cut(strings.TrimSpace(raw), ":")
		if kind != "agent" {
			continue
		}
		name, _, _ := strings.Cut(value, "@")
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			out = append(out, name)
		}
	}
	return out
}
