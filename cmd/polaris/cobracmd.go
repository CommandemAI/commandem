package main

// Cobra dispatch tree. Polaris's verb count overshot the original
// stdlib-flag trigger (run() once held a ~30-case switch); this
// migration replaces that switch + printRootHelp with a cobra
// command tree.
//
// Doctrine in CLAUDE.md noted the deferral on cobra was principled
// ("the flat switch is still readable and the flag-before-positional
// quirk is documented; revisit if subcommand structure (nested/
// grouped) is needed"). This first cut KEEPS each verb's existing
// stdlib-flag parsing inside its cmdXxx() function, with
// DisableFlagParsing forwarding raw argv. That preserves behavior
// byte-for-byte across all 31 verbs, gives `polaris -h` and
// `polaris <verb> -h` automatic help, and unblocks a later per-verb
// migration to native cobra flags (which is what fixes the
// flag-before-positional quirk).
//
// Exit codes are preserved via a sentinel error type: each cmdXxx
// returns int; non-zero codes flow up as *exitErr; main()
// translates to os.Exit. cobra's own errors (unknown subcommand,
// help requested) become exit 0 or 2 as appropriate.

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

// exitErr carries a non-zero exit code out of a RunE callback so
// main() can translate it to os.Exit(code). The error string is
// never user-visible (cobra's SilenceErrors + the explicit unwrap
// in main keep it internal).
type exitErr struct{ code int }

func (e *exitErr) Error() string { return fmt.Sprintf("polaris exit %d", e.code) }

// wrap adapts an existing cmdXxx(args []string) int into a cobra
// RunE. A zero return is success; non-zero becomes an *exitErr.
func wrap(fn func([]string) int) func(*cobra.Command, []string) error {
	return func(_ *cobra.Command, args []string) error {
		if code := fn(args); code != 0 {
			return &exitErr{code: code}
		}
		return nil
	}
}

// newRootCmd builds the full polaris command tree. Constructed in a
// function (not a package-level var) so tests can build a fresh tree
// per case if they want; the binary uses Execute() once from main.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "polaris",
		Short: "Personal command center for coordinating coding work across projects.",
		Long: "polaris is a Go single-binary cross-project command center.\n" +
			"Sources fan out in parallel (git/gh/claude/vscode/registry),\n" +
			"the attention bucket surfaces what actually needs you, and\n" +
			"dispatch verbs (open/run/ask/approve/chat/...) act on it.\n\n" +
			"See `polaris <verb> -h` for per-verb help.",
		Version: resolveVersion(),
		// Each subcommand below uses DisableFlagParsing and delegates
		// to its existing cmdXxx function, which owns its own flag
		// parsing + usage. SilenceUsage stops cobra from printing
		// usage on the *exitErr returned by wrap() -- the cmdXxx
		// already printed its own diagnostic on the way out.
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("polaris {{.Version}}\n")

	// Verbs are added in the same order printRootHelp listed them so
	// `polaris --help`'s auto-generated section reads consistently.
	for _, c := range subcommands() {
		root.AddCommand(c)
	}
	return root
}

// subcommands returns each verb as a cobra.Command delegating to the
// existing cmdXxx function. DisableFlagParsing=true means every flag
// and positional is forwarded verbatim to the existing parser, so
// behavior is byte-faithful with the prior switch dispatch.
func subcommands() []*cobra.Command {
	return []*cobra.Command{
		leaf("status", "Cross-project status (sources: registry + git + gh + claude).", cmdStatus),
		leaf("open", "Open a project in claude (default), VS Code, or Terminal.", cmdOpen),
		leaf("ack", "Mute a project from the attention bucket until its state changes.", cmdAck),
		leaf("snooze", "Defer a project from the attention bucket for a duration.", cmdSnooze),
		leaf("log", "Tail the most recent log file for a project.", cmdLog),
		leaf("stream", "Long-lived NDJSON stream of status snapshots + attention deltas.", cmdStream),
		leaf("ui", "Interactive terminal UI (SSH-friendly); live status + dispatch.", cmdUI),
		leaf("sync", "One-way push of current status to a sink (notion). --dry-run.", cmdSync),
		leaf("brief", "Sync polaris-awareness + standing directives into every project's CLAUDE.md.", cmdBrief),
		leaf("version", "Print the build-stamped version; --check notifies if newer.", cmdVersion),
		leaf("update", "Explicit self-update via go install @latest (never automatic).", cmdUpdate),
		leaf("projects", "List all projects in polaris's registry.", cmdProjects),
		leaf("migrate", "Import beacon's project registry into polaris's.", cmdMigrate),
		leaf("init", "Scaffold a polaris.toml manifest in the current dir.", cmdInit),
		leaf("add", "Add a project to polaris's central registry from its polaris.toml.", cmdAdd),
		leaf("remove", "Un-track a project from polaris's registry (in-repo polaris.toml kept).", cmdRemove),
		leaf("check", "Run a project's check_command on demand.", cmdCheck),
		leaf("run", "Start a project's run_command (detached, in its own process group).", cmdRun),
		leaf("stop", "Stop a project's running command (by process_pattern).", cmdStop),
		leaf("next", "Dequeue + start the next queue_file entry for a project.", cmdNext),
		leaf("ask", "Run a headless claude agent in --mode plan (dry-run) by default.", cmdAsk),
		leaf("approve", "Execute the plan a prior `ask` stored, or runner-awaiting runs.", cmdApprove),
		leaf("enqueue", "Queue a cross-project agent task (state-only; no run).", cmdEnqueue),
		leaf("queue", "List queued/in-flight/finished runner runs.", cmdQueue),
		leaf("kill", "Hard kill the agent runtime + drop a cross-process stop sentinel.", cmdKill),
		leaf("runner", "Opt-in PLAN-ONLY unattended loop draining the queue.", cmdRunner),
		leaf("sessions", "List claude sessions for a project; --view tails one.", cmdSessions),
		leaf("chat", "Live bidirectional Claude proxy as NDJSON.", cmdChat),
		leaf("config", "List or show a project's claude config files.", cmdConfig),
		leaf("stats", "Per-project stats: messages, tokens, git commits/files.", cmdStats),
		leaf("usage", "Aggregate Claude usage across projects.", cmdUsage),
		leaf("account", "Show the active claude account / login state.", cmdAccount),
		leaf("daemon", "Foreground check-runner loop (launchd-managed in production).", cmdDaemon),
		leaf("history", "Tail polaris's check transition log (history.jsonl).", cmdHistory),
		leaf("control", "HTTP control surface (loopback-only, bearer-token, read-only verbs).", cmdControl),
		leaf("agents", "List .claude/agents/*.md across registered projects (observation only).", cmdAgents),
		hidden("__chat-permission-hook", cmdChatPermissionHook),
	}
}

func leaf(use, short string, fn func([]string) int) *cobra.Command {
	return &cobra.Command{
		Use:                use,
		Short:              short,
		DisableFlagParsing: true,
		RunE:               wrap(fn),
		SilenceUsage:       true,
		SilenceErrors:      true,
	}
}

// hidden constructs a leaf that does not appear in `polaris -h`.
// claude spawns __chat-permission-hook as the chat PreToolUse hook;
// it is not a user-facing verb.
func hidden(use string, fn func([]string) int) *cobra.Command {
	c := leaf(use, "", fn)
	c.Hidden = true
	return c
}

// execute runs the cobra tree and translates its result into the
// integer exit code main() returns to the OS. Lives next to the
// dispatch tree so the contract (zero-exit on success, *exitErr
// for a verb's own non-zero exit, exit 2 for cobra-level errors
// like unknown command) is colocated and unit-testable.
func execute(args []string) int {
	root := newRootCmd()
	root.SetArgs(args)
	err := root.Execute()
	if err == nil {
		return 0
	}
	if ec, ok := err.(*exitErr); ok {
		return ec.code
	}
	// cobra-level error (unknown subcommand, bad flag at root). cobra
	// already wrote its error + usage to stderr via SilenceErrors
	// being false at root, BUT we set SilenceErrors=true to keep
	// verb-level *exitErr output clean, so emit the cobra error now.
	fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
	return 2
}
