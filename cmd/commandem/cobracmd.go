package main

// Cobra dispatch tree. Commandem's verb count overshot the original
// stdlib-flag trigger (run() once held a ~30-case switch); this
// migration replaced that switch + printRootHelp with a cobra
// command tree.
//
// The migration landed in two stages. Stage one kept each verb's
// existing stdlib-flag parsing inside cmdXxx and had cobra forward raw
// argv (a thin wrapper) -- behavior-preserving, but it carried the
// stdlib `flag` flag-before-positional quirk per verb. Stage two (now
// complete) moved every flag-carrying verb to native cobra/pflag flags
// via leafCobra: the verb's flags are declared ONCE on the cobra set and
// the handler reads them off the *cobra.Command. That fixed the quirk
// (flags parse in any position) and removed the second FlagSet + the
// argv reconstruction entirely. Flag-less verbs use plain leaf.
//
// Exit codes are preserved via a sentinel error type: each cmdXxx
// returns int; non-zero codes flow up as *exitErr; main()
// translates to os.Exit. cobra's own errors (unknown subcommand,
// help requested) become exit 0 or 2 as appropriate.

import (
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/quick"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// exitErr carries a non-zero exit code out of a RunE callback so
// main() can translate it to os.Exit(code). The error string is
// never user-visible (cobra's SilenceErrors + the explicit unwrap
// in main keep it internal).
type exitErr struct{ code int }

func (e *exitErr) Error() string { return fmt.Sprintf("commandem exit %d", e.code) }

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

// newRootCmd builds the full commandem command tree. Constructed in a
// function (not a package-level var) so tests can build a fresh tree
// per case if they want; the binary uses Execute() once from main.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "commandem",
		Short: "Personal command center for coordinating coding work across projects.",
		Long: "commandem is a Go single-binary cross-project command center.\n" +
			"Sources fan out in parallel (git/gh/claude/vscode/registry),\n" +
			"the attention bucket surfaces what actually needs you, and\n" +
			"dispatch verbs (open/run/ask/approve/chat/...) act on it.\n\n" +
			"New here? Run `commandem scan` to register the repos in ~/Code\n" +
			"(or `commandem import` if you already use claude), then `commandem status`.\n\n" +
			"Flag conventions (consistent across the surface):\n" +
			"  <pattern>    project by exact name, unique prefix, or substring\n" +
			"  --json       machine-readable output (object with a named key)\n" +
			"  --apply      WRITE files (brief/doctor/health); default is dry-run\n" +
			"  --execute    SPEND tokens (review/eval/orchestrate); default dry-run\n" +
			"  --dry-run    preview a dispatch verb (run/pull/sync) that else acts\n" +
			"  --watch      re-poll a loop (kubectl sense); --follow tails a file\n" +
			"  --yes        skip the confirmation prompt\n\n" +
			"Color follows the terminal (NO_COLOR / COMMANDEM_COLOR=always|never).\n" +
			"See `commandem <verb> -h` for per-verb help.",
		Version: resolveVersion(),
		// Each subcommand below uses DisableFlagParsing and delegates
		// to its existing cmdXxx function, which owns its own flag
		// parsing + usage. SilenceUsage stops cobra from printing
		// usage on the *exitErr returned by wrap() -- the cmdXxx
		// already printed its own diagnostic on the way out.
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("commandem {{.Version}}\n")

	// Verbs are added in the same order printRootHelp listed them so
	// `commandem --help`'s auto-generated section reads consistently.
	for _, c := range subcommands() {
		switch c.Name() {
		case "autopilot", "ask", "orchestrate", "conduct", "review", "audit":
			c.PreRunE = func(cmd *cobra.Command, _ []string) error {
				value, _ := cmd.Flags().GetString("role")
				if value != "" && value != "super" && value != "worker" && value != "research" && value != "trivial" {
					fmt.Fprintln(os.Stderr, "commandem: unknown role", value)
					return &exitErr{code: 2}
				}
				return nil
			}
			if c.Flags().Lookup("role") == nil {
				c.Flags().String("role", "", "Task role (super|worker|research|trivial); overrides complexity demotion.")
			}
		}
		if c.Name() == "projects" {
			c.AddCommand(projectDashboardCommand())
		}
		if c.Name() == "chat" {
			c.AddCommand(chatSwitchAccountCommand())
			c.AddCommand(chatOpenCommand())
		}
		root.AddCommand(c)
	}
	root.AddCommand(landCommand())
	// Shell completion (hidden -- plumbing, not a user-browsed verb).
	root.AddCommand(completionCmd())
	// Plugin management.
	root.AddCommand(leafCobra("plugins [search|show|official|install|remove|publish|init|verify|run|enable|timeout] ...",
		"List installed plugins, or browse/install/publish community plugins via a registry.",
		func(fs *pflag.FlagSet) {
			fs.Bool("json", false, "Emit machine-readable JSON (list/search/show/official).")
			fs.Bool("path", false, "Print the plugins directory path and exit.")
			fs.String("registry", "", "Registry base URL (or COMMANDEM_RECIPE_REGISTRY).")
			fs.Bool("featured", false, "With list/search: only the featured plugins.")
			fs.String("submitter", "", "With publish: your name/handle for provenance.")
			fs.Bool("yes", false, "With install: skip the confirmation prompt (refused when capabilities expand).")
			fs.Bool("app-confirmed", false, "With hook bind/mode clean: the caller is the app after its own confirmation. Best effort; a same-user process could pass it.")
			fs.Bool("accept-capabilities", false, "With install/update: explicitly accept a capability EXPANSION.")
			fs.Duration("timeout", 0, "With run: kill the plugin's process group after this long (default: saved setting, else 10m).")
			fs.String("version", "", "With install: pin the version to install (refuse anything else).")
			fs.String("expect-sha", "", "With install: pin the reviewed sha256 (refuse a different build).")
		}, cmdPluginsCobra))

	// Group the ~80-verb surface so `commandem -h` reads as the conceptual
	// taxonomy (Status / Dispatch / Agent runtime / Registry / Channels /
	// Self-management) instead of one alphabetized wall. Purely additive:
	// a verb absent from verbGroupID falls into cobra's "Additional
	// Commands". Also attach the rm/ls aliases here (cobra resolves them
	// to the canonical verb; the real names are unchanged).
	root.AddGroup(verbGroups()...)
	aliases := map[string][]string{"remove": {"rm"}, "projects": {"ls"}, "persona": {"guardrails"}}
	for _, c := range root.Commands() {
		if g, ok := verbGroupID[c.Name()]; ok {
			c.GroupID = g
		}
		if a, ok := aliases[c.Name()]; ok {
			c.Aliases = a
		}
	}

	// Enum flags (--mode/--effort/--agent/--model/--quality) complete to their
	// candidate set instead of falling back to filename completion.
	registerFlagValueCompletions(root)

	refuseStrayPositionals(root)
	return root
}

// subcommands returns each verb as a cobra.Command delegating to its
// cmdXxx function. Flag-carrying verbs use leafCobra: cobra parses their
// flags (in any position on the command line) and the handler reads them
// off the *cobra.Command. Flag-less verbs use plain leaf
// (DisableFlagParsing=true) because the quirk doesn't apply.
//
// verbGroups defines the `commandem -h` sections (cobra renders them in
// this order). IDs are referenced by verbGroupID.
func verbGroups() []*cobra.Group {
	return []*cobra.Group{
		{ID: "status", Title: "Status & observation:"},
		{ID: "dispatch", Title: "Dispatch:"},
		{ID: "agent", Title: "Agent runtime:"},
		{ID: "registry", Title: "Registry & hygiene:"},
		{ID: "channels", Title: "Channels & servers:"},
		{ID: "self", Title: "Self-management:"},
	}
}

// verbGroupID maps each verb to its help group. A verb omitted here lands
// in cobra's "Additional Commands" -- safe, never an error. Keep in step
// with verbGroups (an ID here must exist there or cobra rejects it).
var verbGroupID = map[string]string{
	// Status & observation
	"status": "status", "log": "status", "stream": "status", "ui": "status",
	"sessions": "status", "trace": "status", "config": "status", "stats": "status", "usage": "status", "metrics": "status",
	"complexity": "status",
	"history":    "status", "search": "status", "chatsearch": "status", "context": "status", "context-inspect": "status", "monitor": "status", "observe": "status", "journal": "status", "replay": "status", "links": "status", "vulns": "status", "codescan": "status", "diff": "status", "repos": "status", "screenshots": "status",
	"activity": "status", "comment": "status", "stalled": "status", "pressure": "status", "gitguard": "status",
	"board": "status",
	"stash": "status", "reviews": "status", "inbox": "status", "deps": "status", "time": "status", "pr": "agent",
	"capacity": "status", "digest": "status", "week": "status", "plan": "status", "gate": "status", "limits": "status", "privacy": "status", "cost": "status", "tokens": "status", "waste": "status", "projects": "status",
	// Dispatch
	"open": "dispatch", "ack": "dispatch", "snooze": "dispatch", "check": "dispatch",
	"run": "dispatch", "stop": "dispatch", "exec": "dispatch", "announce": "dispatch", "steer": "dispatch", "next": "dispatch", "ask": "dispatch",
	"quick":   "dispatch",
	"deploy":  "dispatch",
	"release": "dispatch",
	"approve": "dispatch", "chat": "dispatch", "pull": "dispatch", "rewind": "dispatch",
	// Agent runtime
	"enqueue": "agent", "launch": "agent", "retry": "agent", "saturate": "agent", "handoff": "agent", "transition": "agent", "assist": "agent", "audit": "agent", "queue": "agent", "swarm": "agent", "squadron": "agent", "admiral": "agent", "lane-park": "agent", "orders": "agent", "share": "agent", "op": "agent", "runner": "agent", "kill": "agent", "fleet": "agent", "deployment": "agent", "a2a": "agent", "cap": "agent",
	"autopilot": "agent", "orchestrate": "agent", "conduct": "agent", "evidence": "agent", "debrief": "agent", "nudge": "agent",
	"agents": "agent", "skills": "agent", "approvals": "agent", "approve-tool": "agent",
	"review": "agent", "auto-triage": "agent", "brief-me": "agent",
	"commit":        "agent",
	"eval-codebase": "agent", "route": "agent", "measure": "agent", "experiment": "agent",
	"model":  "agent",
	"policy": "agent",
	"roles":  "agent", "hooks": "agent",
	"analyze":  "agent",
	"remember": "agent", "recall": "agent", "suggest": "agent", "post-commit": "agent", "issue": "agent",
	"tell":   "agent",
	"design": "agent", "profile": "agent",
	// Registry & hygiene
	"provider": "registry", "acp": "registry",
	"add": "registry", "remove": "registry", "rename": "registry", "icon": "registry", "scan": "registry", "import": "registry", "doctor": "registry",
	"health": "registry", "brief": "registry", "onboard": "registry", "identity": "registry", "persona": "registry", "theme": "registry", "init": "registry", "new": "registry", "adopt": "registry",
	"tag": "registry", "tags": "registry", "group": "registry", "smartgroup": "registry", "workspace": "registry", "recipe": "registry", "registry": "registry", "migrate": "registry",
	"archive": "registry", "notes": "registry", "bisect": "registry", "window": "registry", "land": "registry", "workbench": "registry", "lane": "agent", "slot": "registry", "vm": "registry", "refusals": "registry", "push": "agent", "diag": "registry", "terminal": "dispatch", "instructions": "registry", "attention-feedback": "status", "decision": "status",
	"vscode": "registry", "roadmap": "registry", "merge-driver": "registry", "manifest": "registry",
	"redact": "registry", "store": "registry", "support": "registry",
	// Channels & servers
	"control": "channels", "web": "channels", "node": "channels", "pair": "channels", "link": "channels", "yolo": "agent", "webhook": "channels", "slack": "channels",
	"notify": "channels", "triggers": "channels", "automations": "channels", "sync": "channels", "sync-state": "channels", "mcp": "channels",
	"plugins": "channels", "org": "channels",
	// Self-management
	"version": "self", "update": "self", "backup": "self", "prefs": "self",
	"man":   "self",
	"focus": "self", "reminders": "self", "owner-steps": "status", "env": "self", "account": "self", "claude-check": "self", "clis": "self", "daemon": "self",
	"statusline": "self", "setup": "self",
}

// Type rule for register funcs: pflag.Bool for booleans (so `--clear`
// with no value works), pflag.String for everything else (duration/
// int strings re-parse correctly through stdlib on the way through).
func subcommands() []*cobra.Command {
	return []*cobra.Command{
		leafCobra("setup [agents|cli]", "`setup cli --install|--uninstall|--status` links the app's embedded CLI onto PATH (a symlink in a directory you own; never root). Read-only agent-account inventory, or opt-in infra status with --only gh|wrangler|notion|linear. `setup agents` shows each agent's install, version, account and support level, and with --install installs ONE missing agent from the vetted catalog (confirms once). See account, doctor --deps, clis and provider.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the selected read-only setup inventory as JSON.")
				fs.Bool("check", false, "Exit 1 if any selected item is not confirmed ready.")
				fs.String("only", "", "Select agents, a vendor, exact agent.vendor.profile IDs (comma-separated), or exactly one of gh, wrangler, notion, linear, signing.")
				fs.String("agent", "", "With setup agents: limit to one catalog agent (claude, codex, gemini, antigravity, grok, copilot, goose, aider, muse).")
				fs.Bool("install", false, "With setup agents --agent ID: install that missing agent from the vetted catalog (shows the exact source and command; confirms once).")
				fs.Bool("yes", false, "With --install: skip the confirmation (required with --json).")
				fs.Bool("plan", false, "With --install (agents or cli): preview only. Shows the exact command, source, publisher and (script installers) the downloaded size and sha256, runs nothing and writes no receipt. A script installer that edits your shell profile (Antigravity) says so and names the file first.")
				fs.String("sha256", "", "With --install of a script installer: refuse unless the downloaded file has this sha256.")
				fs.Bool("uninstall", false, "With setup cli: remove the commandem link, only if it points into a Commandem app.")
				fs.Bool("status", false, "With setup cli: show whether the command is installed, and whether another commandem shadows it.")
				fs.String("dir", "", "With setup cli: use this directory instead of choosing one (tests and manual control).")
				fs.String("source", "", "With setup cli --install: link this Contents/Helpers/commandem instead of the running binary.")
			}, cmdSetup),
		withProjectCompletion(leafCobra("status [pattern]", "Cross-project status (sources: registry + git + gh + claude). Optional pattern scopes the result; --since shows what changed.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
				fs.Bool("by-group", false, "Section the output by project group.")
				fs.Duration("since", 0, "Show what CHANGED in this lookback window (e.g. 24h) instead of the current snapshot.")
				fs.Int("top", 0, "Show only the N most-urgent attention items (0 = all).")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes (commandem workbench new) in the listing; hidden by default.")
			}, cmdStatus)),
		withProjectCompletion(leafCobra("open [flags] <pattern>", "Open a project in a coding agent (claude default), VS Code, Terminal, or Pathem. From inside tmux, opens a new tmux window instead of Terminal.app.",
			func(fs *pflag.FlagSet) {
				fs.String("shell-session", "", "Manage a persistent local terminal: list, create, attach, close, or close-all (every holder Commandem started); never silently recreate a missing holder.")
				fs.String("session-id", "", "Exact terminal epoch for shell-session attach/close.")
				fs.Bool("fleet", false, "With shell-session, use the app-level terminal rooted in the home directory.")
				fs.String("label", "", "With shell-session create: a label for the tab (at most 64 characters).")
				fs.String("origin", "", "With shell-session create: who opened the tab, owner or agent.")
				fs.String("lane", "", "With shell-session create: the agent lane that asked for the tab.")
				fs.String("request", "", "With shell-session create: the terminal request id the tab answers.")
				fs.Bool("no-integration", false, "With shell-session create: start a plain shell with no command marks.")
				fs.Bool("exclude-scrollback", false, "Exclude the affected terminal holders from saving scrollback.")
				_ = fs.MarkHidden("exclude-scrollback")
				fs.Bool("restore", false, "With shell-session create: show saved terminal history after first attach.")
				fs.Bool("save-scrollback", false, "With shell-session close-all: save bounded scrollback from attached tabs before closing.")
				fs.StringArray("skip-project", nil, "With --save-scrollback: skip this project; may be repeated.")
				fs.Bool("json", false, "Emit terminal-session references as JSON; attach is a PTY operation.")
				fs.Bool("claude", false, "Open a claude session in the project working_dir (default).")
				fs.Bool("code", false, "Open the project in VS Code.")
				fs.Bool("terminal", false, "Open a Terminal window in the project working_dir.")
				fs.Bool("pathem", false, "Open the project in the Pathem file manager (if installed).")
				fs.String("agent", "", "Coding agent CLI to launch (claude/codex/gemini/copilot/aider/goose, or acp:<name> for a CLI declared via commandem acp add); overrides the project's commandem.toml `agent`. With shell-session create it names the agent that asked for the tab.")
				fs.Bool("print", false, "Print the cd <dir> && exec <agent> launch line to stdout and spawn nothing (for your own keybind / tmux binding).")
				fs.Bool("list-agents", false, "List the known agent CLIs and whether each is installed, then exit.")
				fs.String("cloud", "", "Dispatch a Claude Code `<task>` cloud session for this project instead of opening locally. Needs a claude.ai account and GitHub access to the repo (Claude GitHub App or /web-setup); opens in a real Terminal tab because Anthropic's CLI refuses to create a cloud session outside an interactive terminal.")
				fs.Bool("teleport", false, "Pull a cloud session into a local terminal (claude --teleport), via the interactive session picker.")
			}, cmdOpen)),
		withProjectCompletion(leafCobra("ack [flags] <pattern>", "Mute a project (or one of its failing checks) from the attention bucket until its state changes.",
			func(fs *pflag.FlagSet) {
				fs.Bool("clear", false, "Remove existing ack instead of adding one.")
				fs.String("check", "", "Acknowledge ONE failing check by name instead of the whole project (keyed by project + check name + a hash of its current failure message, so a NEW failure message on the same check still resurfaces). Project-level ack (no --check) is unchanged.")
				fs.String("for", "", "With --check: optional expiry (Go duration: 1h, 24h, ...). Empty (default) = no expiry; the ack holds until the check's message changes.")
			}, cmdAck)),
		withProjectCompletion(leafCobra("snooze [flags] <pattern>", "Defer a project from the attention bucket for a duration.",
			func(fs *pflag.FlagSet) {
				fs.String("for", "24h", "Snooze duration (Go syntax: 1h, 30m, 24h).")
				fs.Bool("clear", false, "Remove existing snooze instead of adding one.")
			}, cmdSnooze)),
		withProjectCompletion(leafCobra("log [flags] <pattern>", "Tail the most recent log file for a project.",
			func(fs *pflag.FlagSet) {
				fs.StringP("lines", "n", "50", "Number of trailing lines to show.")
				fs.Bool("follow", false, "Tail live (Ctrl-C to exit).")
			}, cmdLog)),
		leafCobra("stream", "Long-lived NDJSON stream of status snapshots + attention deltas.",
			func(fs *pflag.FlagSet) {
				fs.String("interval", "3s", "Polling interval (floor 250ms).")
				fs.String("listen", "", "Host:port to serve over TCP (loopback bind only). Empty = stdout.")
				fs.Bool("monitor", false, "Add typed Monitor snapshots and deltas at a bounded cadence.")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes (commandem workbench new) in every snapshot; hidden by default.")
				fs.Bool("deploy-alerts", false, "Emit deploy_failed events and take the desktop deploy-alert claim. The app passes it; a plain stream must not.")
			}, cmdStream),
		leafCobra("ui", "Interactive terminal UI (SSH-friendly); live status + dispatch.",
			func(fs *pflag.FlagSet) {
				fs.String("interval", "3s", "Live refresh interval.")
			}, cmdUI),
		withProjectCompletion(leafCobra("board [flags] [<project>]", "Read the cross-project message board (all, or one project's thread + what it's working on).",
			func(fs *pflag.FlagSet) {
				fs.IntP("n", "n", 20, "Max messages to show (0 = all).")
				fs.Bool("unread", false, "Only unread messages.")
				fs.Bool("mark-read", false, "Mark the shown messages read.")
				fs.Bool("json", false, "Emit JSON.")
				fs.Bool("history", false, "Read unified board, announce and governed-bus history (read-only).")
				fs.String("source", "", "With --history: board|announce|bus.")
				fs.String("outcome", "", "With --history: filter the recorded outcome.")
				fs.String("lane", "", "With --history: exact sender/recipient or provider.")
				fs.Bool("include-bodies", false, "With --history: request bounded local board excerpts.")
				fs.String("history-privacy", "standard", "With --history: standard|strict|incognito.")
			}, cmdBoard)),
		withProjectCompletion(leafCobra("tell [flags] <project|all> <message>", "Post a note to another project on the message board (pull-based; never triggers a run).",
			func(fs *pflag.FlagSet) {
				fs.String("kind", "note", "Message kind: note|handoff|status.")
				fs.String("from", "", "Sender project (default: the project the cwd is in, else you).")
				fs.String("reply-to", "", "Record an explicit reply to this retained board message ID.")
				fs.Bool("acknowledge", false, "Record a reciprocal peer acknowledgement (requires --reply-to).")
				fs.String("theater", "", "Post to every project whose commandem.toml declares a Campaign in theater `<name>` (no recipient positional in this mode -- usage: tell --theater <name> \"<message>\"; each member gets its own ordinary post, never tell all; unknown theater is refused, naming the ones that exist).")
			}, cmdTell)),
		leafCobra("sync", "Sync status to notion/linear, or inspect provider-neutral planning and collaboration sync.",
			func(fs *pflag.FlagSet) {
				fs.Bool("dry-run", false, "Print intended upserts; make no API calls except read-only Mission polling.")
				fs.String("preview-mission-poll", "", "With planning, --dry-run and --json: compare exact saved Mission bindings via verified gh GET reads (`-` reads stdin); no writes or baseline advancement.")
				fs.String("observe-mission-poll-health", "", "With planning: run the same bounded Mission polling pass as --preview-mission-poll for each saved binding (`-` reads stdin), and record its classified outcome into the separate account/Profile-scoped Mission poll health ledger (sync planning's connection_health). Writes only that ledger; never advances a field baseline.")
				fs.String("api-key-file", "", "Path to API key file (linear target).")
				fs.Bool("json", false, "Emit a versioned machine-readable JSON object.")
				fs.String("preview", "", "With planning: build a deterministic projection from a request JSON file (`-` reads stdin).")
				fs.String("preview-mission", "", "With planning: load an exact registered project's durable Mission into the common preview (`-` reads stdin); no writes or provider calls.")
				fs.String("preview-mission-plan", "", "With planning: route a whole durable Mission -- its fields, dates, design, dependencies AND every identified Task -- through the common projection preview in one bundle (`-` reads stdin); no writes or provider calls.")
				fs.String("preview-campaign", "", "With planning: load an exact registered project's durable Campaign into the common preview (`-` reads stdin); no writes or provider calls.")
				fs.String("preview-task", "", "With planning: preview one exact authored Task by project/Mission/Task identity (`-` reads stdin); no writes or provider calls.")
				fs.String("prepare-apply", "", "With planning: verify approval and prepare apply (`-` reads stdin); no provider I/O.")
				fs.String("prepare-pull", "", "With planning: validate and prepare pull (`-` reads stdin); no provider I/O.")
				fs.String("save-binding", "", "With planning: persist an explicit provider/Profile binding in the shared Connections runtime (`-` reads stdin).")
				fs.String("prepare-github-campaign", "", "With planning: prepare an import-only Campaign binding from exact GitHub discovery and a durable local Campaign (`-` reads stdin); no write or provider call.")
				fs.String("save-review", "", "With planning: persist an exact approved outbound review (`-` reads stdin).")
				fs.String("enqueue-review", "", "With planning: atomically consume a durable review into the shared outbox (`-` reads stdin).")
				fs.String("preview-local-markdown", "", "With collaboration: preview one Local Markdown write and emit its exact review artifact (`-` reads stdin).")
				fs.String("preview-saved-local-markdown-comment", "", "With collaboration: inspect an exact saved destination and preview one local Comment (`-` reads stdin); no writes, destination access or provider calls, apply unavailable.")
				fs.String("preview-saved-local-markdown-comment-delivery", "", "With collaboration: review delivery of one local Comment through its exact saved push-only destination (`-` reads stdin); no writes or destination access.")
				fs.String("preview-native-local-markdown-comment-delivery", "", "With collaboration: capture an exact stored Comment and review its saved push-only destination (`-` reads stdin); read-only preview, apply sends the reviewed snapshot.")
				fs.String("apply-saved-local-markdown-comment-delivery", "", "With collaboration: deliver only the exact reviewed Comment through its saved push-only destination (`-` reads stdin); requires --approve-digest from the delivery preview, no configuration changes.")
				fs.String("preview-local-markdown-setup", "", "With collaboration: preview configuration of an existing Local Markdown directory (`-` reads stdin); no content export or state write.")
				fs.String("apply-local-markdown-setup", "", "With collaboration: create only the exact reviewed Local Markdown destination (`-` reads stdin); requires --approve-digest, no content export.")
				fs.String("preview-binding-removal", "", "With collaboration: review removal of an unused saved destination configuration (`-` reads stdin); no writes, destination access or provider calls.")
				fs.String("apply-binding-removal", "", "With collaboration: remove only the exact reviewed unused configuration and empty checkpoint (`-` reads stdin); requires --approve-digest, never deletes content.")
				fs.String("inspect-obsidian-vault", "", "With collaboration: inspect an existing Obsidian vault's dedicated Markdown folder; no files are created or read for content.")
				fs.String("inspect-git-workspace", "", "With collaboration: inspect local Git branch/path prerequisites (`-` reads stdin); no writes, synchronization or remote authentication.")
				fs.String("preview-git-delivery", "", "With collaboration: review an explicit Git remote/branch/path delivery (`-` reads stdin); reads the remote, no persistent configuration or content writes.")
				fs.String("apply-git-delivery", "", "With collaboration: deliver the exact reviewed Git plan (`-` reads stdin); requires --approve-digest and retains stale-write preconditions.")
				fs.String("pull-git-binding", "", "With collaboration: observe one saved Git binding into the inbox; reports event count, no native content import.")
				fs.String("preview-webdav-delivery", "", "With collaboration: review delivery to one exact existing HTTPS collection (`-` reads stdin); no credentials, HTTP or persistent writes. JSON includes private review content.")
				fs.String("apply-webdav-delivery", "", "With collaboration: deliver the exact reviewed WebDAV plan (`-` reads stdin); requires --approve-digest and an explicitly named environment credential.")
				fs.String("pull-webdav-binding", "", "With collaboration: observe one saved WebDAV binding into the inbox; reports event count, no native content import.")
				fs.String("retry-webdav-delivery", "", "With collaboration: retry one exact saved WebDAV operation through its existing approved outbox; preserves retry deadlines and delivery identity.")
				fs.String("inspect-native-source", "", "With collaboration: capture one exact current native Note or Comment (`-` reads stdin); no writes or delivery approval. JSON includes selected content for private review.")
				fs.String("inspect-native-note-inventory", "", "With collaboration: inspect current native Note identities for one exact project (`-` reads stdin); no native writes or delivery approval. JSON includes private titles.")
				fs.String("inspect-native-catalog", "", "With collaboration: explicitly search current native Note/Comment selectors for one exact project (`-` reads stdin); local metadata only, private excluded unless requested, no context admission.")
				fs.String("inspect-native-comment-inventory", "", "With collaboration: enumerate current native Comment selectors for one exact project (`-` reads stdin); explicit local metadata only, private excluded unless requested, no context admission.")
				fs.String("preview-note-resolution", "", "With collaboration: preview a local-only Note conflict choice (`-` reads stdin); preserves both branches.")
				fs.String("apply-note-resolution", "", "With collaboration: apply the exact reviewed local Note resolution (`-` reads stdin); no provider write.")
				fs.String("preview-delivery-retry", "", "With collaboration: reopen an exact durable Local Markdown delivery for review (`-` reads stdin); no writes.")
				fs.Bool("inspect-recovery-inbox", false, "With collaboration and --json: inspect durable pending retries and conflicts with causal revision evidence; no writes or provider access.")
				fs.String("preview-recovery-retries", "", "With collaboration, --dry-run and --json: inspect a bounded exact retry selection through the existing review engine (use - for stdin); no writes or provider access.")
				fs.String("apply-delivery-retry", "", "With collaboration: retry the exact reviewed durable delivery (`-` reads stdin); preserves deadlines, leases and idempotency.")
				fs.String("apply-local-markdown", "", "With collaboration: apply an exact reviewed Local Markdown plan (`-` reads stdin).")
				fs.String("preview-forge-comment", "", "With collaboration: preview one GitHub forge comment write from a request JSON file and emit its exact review artifact (`-` reads stdin); discloses cleanly when forge=none.")
				fs.String("preview-mission-comment", "", "With collaboration: compose a roadmap Mission comment against its durable Planning binding and preview the resulting forge comment write (`-` reads stdin); apply with --apply-forge-comment.")
				fs.String("apply-forge-comment", "", "With collaboration: apply an exact reviewed forge comment plan via gh (`-` reads stdin).")
				fs.String("approve-digest", "", "With a collaboration apply operation: exact review digest shown by preview.")
				fs.String("migrate-github", "", "With planning: preview migration of one project's shipped Mission-to-Issue links into shared bindings.")
				fs.String("discover-github", "", "With planning: read GitHub Issues, Milestones, and linked Projects capabilities for one project.")
				fs.String("github-repository", "", "With --migrate-github or --discover-github: exact owner/repo (required).")
				fs.String("github-login", "", "With --discover-github: select and verify a stored github.com login without switching the active gh account.")
				fs.Bool("apply-migration", false, "With --migrate-github: atomically import the previewed identities into local shared state; never contacts GitHub.")
				fs.String("connection-account", "default", "With GitHub migration/discovery: Connection account identity.")
				fs.String("connection-profile", "default", "With GitHub migration/discovery: Connection Profile identity.")
				fs.String("credential-ref", "", "With --migrate-github: optional environment-variable or keychain:item reference; never a secret value.")
			}, cmdSync),
		leafCobra("slack", "Post attention-bucket changes to Slack via Incoming Webhook.",
			func(fs *pflag.FlagSet) {
				fs.String("webhook-url", "", "Slack Incoming Webhook URL (https; interactive use).")
				fs.String("webhook-file", "", "Read the webhook URL from this file (what --install's agent uses; keep it 0600).")
				fs.Bool("watch", false, "Continuous: post on attention state changes.")
				fs.String("interval", "30s", "Polling interval for --watch (floor 5s).")
				fs.Bool("install", false, "Install a launchd agent for persistent Slack delivery.")
				fs.Bool("uninstall", false, "Remove the Slack launchd agent.")
				fs.Bool("test", false, "Send a test message and confirm delivery.")
			}, cmdSlack),
		leafCobra("brief", "Sync Commandem awareness + standing directives into every project's CLAUDE.md (writes files; not `brief-me`).",
			func(fs *pflag.FlagSet) {
				fs.Bool("apply", false, "Write the changes (default: dry run, writes nothing).")
				fs.Bool("morning", false, "Show the morning brief (what finished or failed overnight, owner steps waiting, the nightly result, usage headroom) from deterministic data; with --json emits {\"morning_brief\": {...}}. Writes nothing.")
				fs.Bool("dismiss", false, "With --morning: dismiss today's brief (it shows again tomorrow).")
				fs.Bool("edit", false, "Open the directives source (directives.md) in $EDITOR, then exit.")
				fs.String("group", "", "Scope to one group's projects, and append that group's directives.")
				fs.Bool("mirrors", false, "Create missing AGENTS.md + GEMINI.md mirrors; existing mirrors always sync.")
				fs.Bool("sections", false, "List the directives.md sections (id, title, body) and the file hash, then exit; with --json emits {\"sections\": [...], \"hash\": ...}.")
				fs.String("section-set", "", "Replace the body of one directives section (id from --sections); needs --expect-hash and --body-file; optional --title renames it.")
				fs.String("section-add", "", "Append a new directives section with this title; needs --expect-hash and --body-file.")
				fs.String("section-delete", "", "Delete one directives section (id from --sections); needs --expect-hash and --yes.")
				fs.String("expect-hash", "", "With a section write: the hash --sections returned; the write is refused (exit 3) if the file changed since.")
				fs.String("body-file", "", "With --section-set/--section-add: file holding the section body, or - for stdin.")
				fs.String("title", "", "With --section-set: a new title for the section.")
				fs.Bool("yes", false, "With --section-delete: confirm the deletion.")
				fs.Bool("json", false, "With --sections or a section write: emit machine-readable output.")
			}, cmdBrief),
		leafCobra("onboard", "Configure the standard directive modules (privacy/secrets/finish/commit) that `brief` propagates.",
			func(fs *pflag.FlagSet) {
				fs.String("enable", "", "Enable a module by id (core: privacy|secrets|finish|commit; bundled: ask-options|workbench|roadmap|board|no-publish|background-wait|rename-folder|american-spelling|reply-headings|fan-out|causal|validate-sample|lanes|name-subagents-by-role|name-things-not-ids|scannable-replies).")
				fs.String("disable", "", "Disable a module by id (same ids as --enable; run `onboard` to list them).")
				fs.String("set", "", "Set a param: <module>.<param>=<value> (privacy.pseudonym=..., finish.tests=local|remote).")
				fs.Bool("preview", false, "Print the rendered directive text for the enabled modules.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdOnboard),
		leafCobra("identity [<pattern>]", "Commit identity: the author name and email for every registered repository; --apply writes repo-local git config and the pre-commit check, --scan counts other author emails.",
			func(fs *pflag.FlagSet) {
				fs.String("mode", "", "leave (do nothing, the default), github-noreply (<id>+<login>@users.noreply.github.com) or custom (--email). With a project: also inherit.")
				fs.String("email", "", "The author email for mode custom.")
				fs.String("name", "", "Optional author name (a pseudonym). Empty leaves user.name alone.")
				fs.String("login", "", "Your GitHub login, for github-noreply when gh cannot be asked.")
				fs.Int64("id", 0, "Your numeric GitHub user id, for github-noreply when gh cannot be asked.")
				fs.Bool("detect", false, "Ask the GitHub CLI (gh api user) for your login and id and show the noreply address.")
				fs.String("enforce", "", "on or off: install the managed pre-commit check that refuses a commit under another author email. With a project: also inherit.")
				fs.Bool("clear", false, "Remove the named project's override so it follows the fleet setting.")
				fs.Bool("apply", false, "Save the setting and write repo-local git config and hooks (default: show the plan, write nothing).")
				fs.Bool("settings-only", false, "With --apply: save the setting but leave every repository untouched.")
				fs.Bool("global", false, "Also plan (or with --apply, write) your global git config. Never touched otherwise.")
				fs.Bool("no-plan", false, "Show only the setting; inspect no repository.")
				fs.Bool("check", false, "For your own pre-commit hook: exit 1 when the commit being made in the current repository carries another author email. Silent otherwise.")
				fs.Bool("scan", false, "Count, per project, the commits on the current branch that carry another author email. Rewrites nothing.")
				fs.Bool("show-emails", false, "Include author email addresses (the scan's per-address counts and each repository's current user.email). Off by default.")
				fs.Bool("json", false, "Emit a JSON object under the key \"identity\".")
			}, cmdIdentity),
		leafCobra("persona [ls | show <name> | apply <name>]", "Guardrails (`persona` still works): bundle directives + policy floor + autonomy into one posture.",
			func(fs *pflag.FlagSet) {
				fs.Bool("dry-run", false, "With apply: preview the changes, write nothing.")
				fs.Bool("yes", false, "With apply: skip the confirmation prompt.")
				fs.Bool("json", false, "Emit machine-readable JSON (ls/show).")
			}, cmdPersona),
		leafCobra("theme [import <file> | ls | use <name> | show [<name>]]", "Full-palette theme engine: import a VS Code theme .json; the app applies it.",
			func(fs *pflag.FlagSet) {
				fs.String("name", "", "With import: override the theme name.")
				fs.Bool("use", false, "With import: activate the theme immediately.")
				fs.Bool("all", false, "With import: import EVERY installed VS Code theme (built-ins + extensions).")
				fs.Bool("none", false, "With use: clear the active theme (revert to presets).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdTheme),
		leafCobra("version", "Print the build-stamped version; --check notifies if newer.",
			func(fs *pflag.FlagSet) {
				fs.Bool("check", false, "Check GitHub for a newer release (notify only).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdVersion),
		leafCobra("update", "Show how to update: the Mac app updater or GitHub Releases (never automatic).",
			func(fs *pflag.FlagSet) {
				fs.Bool("restart-daemon", false, "Also run launchctl kickstart -k on the commandem daemon.")
			}, cmdUpdate),
		leafCobra("man [outfile]", "Generate a groff man page (commandem.1) for the command surface. --json emits the verb tree instead.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the verb tree as JSON (name/short/group) instead of a man page.")
				fs.Bool("markdown", false, "Emit the complete CLI reference as markdown instead of a man page.")
			}, cmdMan),
		leafCobra("projects", "List all projects in Commandem's registry.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes (commandem workbench new) as their own rows; hidden by default (shown as a per-base count instead).")
			}, cmdProjects),
		leaf("merge-driver <roadmap %O %A %B %P | install [dir] [--dry-run]>", "Git merge driver for commandem.toml: keeps both sides when each only appended Missions; real conflicts stay conflicts. `install` wires one repository, never global.", cmdMergeDriver),
		leaf("migrate", "Import beacon's project registry into Commandem's.", cmdMigrate),
		leafCobra("init", "Scaffold a commandem.toml manifest in the current dir.",
			func(fs *pflag.FlagSet) {
				fs.String("name", "", "Project name (default: basename of the target dir).")
				fs.Bool("force", false, "Overwrite an existing commandem.toml.")
			}, cmdInit),
		leafCobra("new", "Create a documents, simple, blank, or coding workspace, or use a GitHub template repo.",
			func(fs *pflag.FlagSet) {
				fs.String("template", "bare", "A built-in scaffold (documents|simple|blank|bare|go|python|node|swift|rust), a curated starter (see --list), or a GitHub template: owner/repo[/subdir][@ref].")
				fs.Bool("force", false, "Proceed if the directory exists. Built-in scaffolds preserve existing files; GitHub templates have separate extraction rules.")
				fs.Bool("list", false, "List built-in templates + curated GitHub starters and exit.")
			}, cmdNew),
		leafCobra("adopt", "Adopt an existing repo (e.g. one teleported from a claude.ai/code web session) as a tracked project, seeding a roadmap from its conversation.",
			func(fs *pflag.FlagSet) {
				fs.Bool("dry-run", false, "Preview what would be registered/seeded; write nothing.")
				fs.Bool("json", false, "Emit the adoption plan as JSON.")
				fs.String("model", "", "Model for roadmap seeding (default: cost-first free/on-device; 'auto' routes).")
			}, cmdAdopt),
		leafCobra("add <path>", "Add a project to Commandem's central registry from its commandem.toml.",
			func(fs *pflag.FlagSet) {
				fs.Bool("yes", false, "Skip the manifest-command confirmation.")
				fs.Bool("json", false, "Emit the registered project name and absolute working_dir as JSON.")
			}, cmdAdd),
		leafCobra("scan [dir]", "Scan a directory tree for git repos and register them in bulk.",
			func(fs *pflag.FlagSet) {
				fs.String("path", "", "Root directory to scan (default: ~/Code); same as the positional <dir>.")
				fs.String("depth", "2", "Maximum recursion depth.")
				fs.Bool("yes", false, "Register all discovered repos without prompting.")
				fs.Bool("dry-run", false, "Preview what would be registered (with detected check_commands); register nothing.")
				fs.Bool("json", false, "Emit discovered candidates (git repos + possible non-git project folders) as JSON; registers nothing, like --dry-run, for a review screen to render.")
				fs.StringSlice("only", nil, "Register exactly this path (repeatable), skipping discovery and the confirmation prompt -- the review screen's apply-selection step.")
				fs.Bool("select-file", false, "Read --only paths (one per line) from stdin instead of flags.")
			}, cmdScan),
		fleetWide(leafCobra("import", "Bootstrap commandem from your claude history: register every project you've used claude in.",
			func(fs *pflag.FlagSet) {
				fs.Bool("apply", false, "Register the discovered projects (default: dry-run list).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String(portableImportPreviewFlag, "", "Read-only portable artifact preview request (file or -); requires --json, refuses --apply.")
				fs.String(archiveSetupFlag, "", "Explicit single-leaf private archive setup; existing safe parent required; needs --privacy and --json.")
				fs.String(archiveInspectFlag, "", "Read-only exact-operation archive inspection at an existing private root; needs --operation-id and --json.")
				fs.String(archiveReadFlag, "", "Read one private external archive; needs --operation-id, --item-index and --json.")
				fs.String(archiveSearchFlag, "", "Literal search in one existing private external archive operation; needs --operation-id, --query and --json.")
				fs.String(archiveQueryFlag, "", "Case-sensitive literal UTF-8 query for --search-archive, at most 512 bytes.")
				fs.String(archiveItemIndexFlag, "", "With --read-archive: exact selected operation item index, 0..255.")
				fs.String(archiveOperationFlag, "", "With --inspect-archive, --read-archive or --search-archive: exact apply receipt.operation_id, not a preview or setup token.")
				fs.String(cursorImportPreviewFlag, "", "Read-only explicitly selected Cursor files request (file or -); requires --json, no apply or native resume.")
				fs.String(cursorImportApplyFlag, "", "Create-only reviewed Cursor files request (file or -); requires --review-digest, --privacy and --json.")
				fs.String(portableImportApplyFlag, "", "Create-only reviewed portable request (file or -); requires --review-digest, --privacy and --json.")
				fs.String(portableImportReviewFlag, "", "With --apply-portable or --apply-cursor: exact fresh digest from the corresponding preview.")
				fs.String("privacy", "", "With --apply-portable, --apply-cursor or --setup-archive: explicit local retention mode (standard|strict); Incognito refuses.")
			}, cmdImport)),
		withProjectCompletion(leaf("remove", "Un-track a project from Commandem's registry (in-repo commandem.toml kept).", cmdRemove)),
		withProjectCompletion(leaf("rename <project> <new-name>", "Rename a registered project (roadmap + comments preserved; groups + ack/snooze state migrated).", cmdRename)),
		withProjectCompletion(leaf("icon <project> <emoji>", "Set a project's avatar emoji (or --clear for the monogram).", cmdIcon)),
		withProjectCompletion(leafCobra("window [show|check|open|hold|release] [<project>]", "Coordinate a project's Git write window for pushes and workbench landings.",
			func(fs *pflag.FlagSet) {
				fs.String("reason", "", "Required explanation for opening, holding, or releasing the window.")
				fs.String("ttl", "", "With hold: duration until the hold expires (default 2h).")
				fs.String("mission", "", "With hold: link a Mission in the base project.")
				fs.Bool("tokenize", false, "With hold --json: return a private release token.")
				fs.Bool("hold-token-stdin", false, "With release: read the private hold token from stdin.")
				_ = fs.MarkHidden("tokenize")
				_ = fs.MarkHidden("hold-token-stdin")
				fs.Bool("json", false, "Emit a named window object.")
			}, cmdWindow)),
		withProjectCompletion(leafCobra("workbench [ls|new|take|claim|owns|land|rm|prune] [agent|provider|slot] [<pattern>]", "Durable per-agent git worktrees: concurrent agents WITHOUT long-lived branches (`take` hands out a free pool slot; `land` returns each branch to trunk; `prune` removes idle ones).",
			func(fs *pflag.FlagSet) {
				fs.Bool("force", false, "With rm: remove even with uncommitted or unlanded commits (discards them).")
				fs.Bool("keep-work", false, "With rm or prune: keep commits, staged work, and unignored files on a local keep/ branch before removing. Incompatible with --force.")
				fs.Bool("landed", false, "With ls: include workbenches whose derived state is landed.")
				fs.Bool("abandoned", false, "With ls: include workbenches whose derived state is abandoned.")
				fs.Bool("stale", false, "With ls: include workbenches whose derived state is stale.")
				fs.Bool("push", false, "With land: also push trunk after a successful fast-forward.")
				fs.String("ready", "", "With land: read a ready.v1 file for the exact source head and warn when review is missing.")
				fs.Bool("rm", false, "With land: also remove the workbench afterward through the same safe path as `rm` (never --force).")
				fs.Bool("json", false, "With ls, prune, take, claim, owns, or rm --keep-work: emit machine-readable workbench state.")
				fs.String("dir", "", "With owns: the tree to check (default the cwd). Exits 0 when the caller may work there, 1 when another lane holds the slot.")
				fs.Bool("apply", false, "With prune: remove eligible idle workbenches (dry-run otherwise).")
				fs.String("release", "", "With take: clear this slot's reservation and owner lease (e.g. claude-2).")
				fs.String("task", "", "With take, new or claim: record the workbench task in the owner lease.")
				fs.String("mission", "", "With take: record the Mission ID or step reference in the owner lease.")
				fs.String("member", "", "With take: record the squadron member ID in the owner lease.")
				fs.String("parent-session", "", "With take: record the sub-agent's parent session ID in the owner lease.")
				fs.String("older-than", "48h", "With prune: minimum idle duration (Go syntax, e.g. 48h) before a workbench is eligible.")
			}, cmdWorkbench)),
		leafCobra("lane ls|start|resume|fresh|stop <project> [<tab>]", "Lane control: list, start, resume, restart fresh or stop a project's chat tabs in the background (owner or Admiral only; the app acts, a receipt is kept).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit JSON with the top-level key lane.")
				fs.Bool("dry-run", false, "Validate and print the request without staging it.")
				fs.String("agent", "", "With start: the agent (claude, codex, ...).")
				fs.String("account", "", "With start: the provider account.")
				fs.String("model", "", "With start: the model.")
				fs.String("note", "", "With stop: a WIP note the tab writes before it closes.")
			}, cmdLane),
		terminalCobra(),
		leafCobra("org [status|ls|enroll|create|join|admit|remove|rotate|rewrap|recover|share|unshare|spend|push|pull|board] [<name>|<project>] [<org>|<email>]", "PREVIEW. Shared board for an organization on a team server: create or join one, admit and remove members, and publish this Mac's project boards encrypted. Confirm this Mac once in the browser; after that every request is signed by its device key, and no token or cookie is kept on disk. `share`, `unshare` and `spend` preview the exact plaintext and send nothing until --apply; `remove` and `rotate` prompt; `push` and `pull` act and take --dry-run where they send. Only status, ls, board, push and pull run inside an unattended agent run or plugin.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit JSON with a named top-level key (org, orgs, board or boards for views; device, servers, admit, remove, rotate, share or push for results).")
				fs.String("server", "", "With enroll, create, join, recover: the team server address (https, or http for localhost only).")
				fs.String("email", "", "With enroll and create: the email you sign in with on the team server.")
				fs.String("fingerprint", "", "With admit: the device fingerprint the invitee read to you over a channel the server does not control (required).")
				fs.String("root-fingerprint", "", "With join: the organization's root fingerprint the owner gave you over a channel the server does not control (required).")
				fs.String("workspace", "", "With join and recover: the workspace id from the owner (org status shows it).")
				fs.String("recovery-file", "", "With create: write the recovery code to this NEW file (mode 0600, refused if it exists or its directory is group/world-writable) instead of the screen; the destination is reserved before anything is created and a failed write never falls back to stdout. With --json the code is omitted and recovery_file is returned.")
				fs.Bool("show-recovery-code", false, "With create: consent to the recovery code being printed once (to the terminal, or to stdout; in the JSON with --json). Without this or --recovery-file, create refuses and makes nothing.")
				fs.Bool("code-stdin", false, "With recover: read the recovery code from one line of stdin (never as an argument).")
				fs.String("level", "", "With share: states (no titles), titles (default) or refs (titles and landed commit ids).")
				fs.Bool("apply", false, "With share, unshare, spend: write and send (preview only otherwise).")
				fs.Bool("dry-run", false, "With push: show what would be published and send nothing.")
				fs.Bool("yes", false, "With remove and rotate: skip the confirmation (required with --json).")
				fs.Bool("no-rotate", false, "With remove: do not start a new key epoch (remove rotates by default; skipping leaves the removed device able to read what is published under the current key until you run rotate).")
				fs.Bool("member", false, "With spend: set your default spend sharing for the whole organization instead of one project.")
				fs.Bool("no-browser", false, "With enroll and create: print the confirmation page address instead of opening the browser.")
				fs.Duration("wait", 0, "With enroll and create: how long to wait for the browser confirmation (default 10m).")
			}, cmdOrg),
		leafCobra("slot [run|status|stats|cancel] [-- <command>...]", "Hold one of this machine's build slots while a heavy command runs (`slot run -- <cmd>`), show who holds them (`slot status`), summarize wait and run times (`slot stats`), or drop a stale queued or running job (`slot cancel <job-id>` or `slot cancel --label L`).",
			func(fs *pflag.FlagSet) {
				fs.String("label", "", "With run: a name shown to waiters and in status.")
				fs.String("priority", "", "With run: fast (reserved fast slot, never demoted), normal, background (nice 10), or release (an RC build the owner waits on: queues ahead of normal and background jobs, bypasses the load hold below the hard ceiling, never interrupts a running job; refused in unattended runs and plugins); default by label.")
				fs.Int("tail", 0, "With run: keep only the last N lines of the command's output (stdout and stderr together) and print them when it ends; the command's exit code is kept. Use instead of piping to tail.")
				fs.String("since", "", "With stats: only runs that finished within this window (e.g. 90m, 36h, 7d).")
				fs.Bool("yes", false, "With cancel: skip the confirmation (required with --json or without a terminal).")
				fs.Bool("json", false, "With status, stats or cancel: emit machine-readable output.")
			}, cmdSlot),
		leafCobra("vm lease <take|renew|release|ls|reap> [<vm>]", "Fleet-wide lease on a Tart VM or simulator so lanes stop colliding (`reap` is a dry run; `--apply` clears dead or expired leases and stops only VMs it reaped).",
			func(fs *pflag.FlagSet) {
				fs.String("owner", "", "Lane holding the lease (default COMMANDEM_SESSION_ID).")
				fs.String("for-project", "", "With take: the project the lease is for (a name, not a scope pattern; the positional is the VM).")
				fs.String("purpose", "", "With take: what the VM is used for.")
				fs.String("kind", "vm", "With take: vm or simulator (a simulator lease is never stopped by reap).")
				fs.Int("pid", 0, "With take: holder pid; the lease is reapable once it dies (default none, expiry only).")
				fs.Duration("ttl", 2*time.Hour, "With take or renew: lease lifetime from now.")
				fs.Bool("force", false, "With release: release a live lease another owner holds.")
				fs.Bool("apply", false, "With reap: clear leases and stop the reaped, running VMs (default dry run).")
				fs.Bool("dry-run", false, "With take, renew or release: check and report without writing.")
				fs.Bool("json", false, "Emit a named object (lease, leases, release or reap).")
			}, cmdVM),
		hiddenCobra(leafCobra("diag <memory|lag> [flags]", "App lag and memory instruments. `diag memory` reads the app's 5-minute memory log and flags a sustained rise (--check exits 1 when rising). `diag lag` takes a 10 s sample of the running app plus a CPU snapshot under diagnostics/lag, without activating it or needing root.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable output under the key memory or lag.")
				fs.Bool("check", false, "With memory: exit 1 when a sustained rise is flagged.")
				fs.Int("seconds", 0, "With lag: sample length in seconds (default 10, max 120).")
				fs.Int("pid", 0, "With lag: sample this process instead of finding the running app.")
				fs.Bool("dry-run", false, "With lag: report the process and files, sample nothing.")
			}, cmdDiag)),
		withProjectCompletion(leafCobra("push [flags] [<pattern>]", "Push one branch to one remote through the repository's pre-push hook, outside the chat sandbox (fast-forward only; never force). Dry-run with --dry-run.",
			func(fs *pflag.FlagSet) {
				fs.String("remote", "origin", "Configured remote name (never a URL). Must resolve to the repository's pinned push destination.")
				fs.String("branch", "", "Local branch to push (default the project's current branch).")
				fs.Bool("dry-run", false, "Validate and show the fixed push plan; send nothing.")
				fs.Bool("json", false, "Emit machine-readable output under the key push.")
				fs.String("receipt", "", "Show the receipt for a push id instead of pushing.")
				fs.Bool("drain", false, "Run the queued push requests for the project now (the chat process does this on its own).")
				for _, name := range pushRefusedFlags {
					fs.Bool(name, false, "Refused: this verb never accepts it.")
					_ = fs.MarkHidden(name)
				}
			}, cmdPush)),
		leafCobra("refusals [--since 7d] [--json]", "Count guardrail refusals (git shim, hook bypass, build slot) and coordinator bounces from the content-free refusal log.",
			func(fs *pflag.FlagSet) {
				fs.String("since", "", "Only rows newer than this window (e.g. 90m, 36h, 7d).")
				fs.Bool("json", false, "Emit machine-readable output under the key refusals.")
			}, cmdRefusals),
		withProjectCompletion(leafCobra("archive [flags] <pattern>", "Archive a project (hide from status); --restore to un-archive; --list to show archived.",
			func(fs *pflag.FlagSet) {
				fs.Bool("restore", false, "Restore an archived project (move back to active registry).")
				fs.Bool("list", false, "List archived projects.")
			}, cmdArchive)),
		withProjectCompletion(leafCobra("check [flags] <pattern>", "Run a project's check_command on demand (or --tag/--group to run a whole set).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("tag", "", "Run checks for every periodic project with this tag.")
				fs.String("group", "", "Run checks for every periodic project in this group.")
				fs.Bool("last", false, "Read the STORED report from the last check run (no re-run): per-result messages + raw output, the file:line carriers the app editor consumes.")
			}, cmdCheck)),
		withProjectCompletion(leaf("run", "Start a project's run_command (detached, in its own process group; not `runner`, the agent loop).", cmdRun)),
		withProjectCompletion(leaf("stop", "Stop a project's running command (by process_pattern).", cmdStop)),
		leafCobra("exec [--all|--group G|--tag T|--theater N] \"<command>\"", "Run a shell command across projects in parallel and aggregate the output (the cross-project broadcast console). Or `exec <pattern> \"<cmd>\"`.",
			func(fs *pflag.FlagSet) {
				fs.Bool("all", false, "Run in every registered project.")
				fs.String("group", "", "Run in every project in this group.")
				fs.String("tag", "", "Run in every project with this tag.")
				fs.String("theater", "", "Run in every project whose commandem.toml declares a Campaign in this theater (composes with --tag/--group/--projects as an intersection; unknown theater is refused, naming the ones that exist).")
				fs.String("projects", "", "Run in this explicit comma-separated project list (the app's Pinned broadcast passes its pinned set here).")
				fs.Bool("dry-run", false, "List the target projects + the command; run nothing.")
				fs.Bool("yes", false, "Skip the multi-project confirmation.")
				fs.Bool("json", false, "Emit per-project results as JSON.")
			}, cmdExec),
		withAnnounceDeferred(withAnnounceNames(withLong(leafCobra("announce [--all|--group G|--tag T|<pattern>] \"<message>\"",
			"Stage an operator note for live chat sessions or durable named tabs; inspect its outcome with --history.",
			func(fs *pflag.FlagSet) {
				fs.Bool("all", false, "Announce to every registered project (in the active workspace).")
				fs.String("group", "", "Announce to every project in this group.")
				fs.String("tag", "", "Announce to every project with this tag.")
				fs.String("theater", "", "Announce to every project whose commandem.toml declares a Campaign in this theater (composes with --tag/--group/--projects as an intersection; unknown theater is refused, naming the ones that exist).")
				fs.String("projects", "", "Announce to this explicit comma-separated project list (the app's Pinned scope passes its set here).")
				fs.Bool("draft", false, "Save a NON-LIVE note as a visible pending-note card for next open, instead of skipping it.")
				fs.Bool("dry-run", false, "List the target projects; stage nothing.")
				fs.Bool("yes", false, "Skip the cost/blast-radius confirmation.")
				fs.Bool("json", false, "Emit staged records, receipts, history or the lane ledger snapshot as JSON (machine mode; no interactive confirm).")
				fs.Bool("history", false, "Show durable stored/delivered/uncertain/drafted/skipped/expired outcomes without message bodies; stage nothing.")
				fs.String("receipt", "", "Inspect one retained note by exact correlation ID; accepts only --json and stages nothing.")
				fs.String("mission", "", "Link one exact live note to a Mission in its destination project (Project@m-id).")
				fs.Bool("force", false, "With --command reload: reload even while a turn is running (interrupts it).")
				fs.String("reason", "", "With --command reload: why (required; shown in the chat and logged).")
				fs.String("command", "", "Send a command to one exact live lane instead of a note (compact: a bare /compact; reload: restart that chat and resume its session, re-reading settings and policy). Needs --to provider@UUID and the project; only the owner at a terminal or the current Admiral; refused inside an agent run or plugin.")
				fs.String("ack", "", "Receiver ack: mark one retained note ID acted on. Requires --evidence; the first ack wins; stages nothing.")
				fs.String("evidence", "", "With --ack: the verifying output you ran and saw (quote it; a claim without output is refused).")
				fs.Bool("archived", false, "With --history: also list archived (routed, expired or pruned) note records, marked as archived; content-free.")
				fs.Bool("lanes", false, "Inspect the persisted chat lane ledger snapshot; not verified live. Accepts only --json; stages nothing.")
				fs.IntP("n", "n", 20, "With --history: maximum recent outcomes (0 = all).")
				fs.String("to", "", "Deliver to this provider (claude, codex, ...), one exact live provider@UUID, or store locally for permanent @name (seven-day expiry).")
				fs.String("from", "", "Sending provider or exact chat address. Defaults to inherited $COMMANDEM_CHAT_ADDRESS, else $COMMANDEM_CHAT_AGENT.")
				fs.String("message-file", "", "Read the message from this file, or - for stdin, so a long brief never sits on the command line. Pass only the project pattern as the argument.")
				fs.String("options", "", "Suggested replies shown on the note, separated by | (e.g. \"yes|no|later\").")
				fs.String("role", "", "Sender role shown on the note header (orchestrator|developer|debugger|reviewer|planner|tester|researcher). Defaults to the sending tab's own Role ($COMMANDEM_CHAT_ROLE); never guessed.")
				fs.String("kind", "", "Declare a note kind (status, ready, failure, decision, question, or bounce). Untagged notes use immediate handling. Valid READY reports use ready. A bounce needs --branch and --reason-class.")
				fs.String("branch", "", "With --kind bounce: the READY branch being sent back.")
				fs.String("reason-class", "", "With --kind bounce: tests_failed, gate_failed, merge_conflict, stale_base, scope_violation, missing_evidence, or other.")
				fs.Bool("as-owner", false, "Mark the note as sent by you, the owner (header \"[operator from the owner]\"). Refused from an agent, plugin or chat-tab context. A person at a terminal is marked automatically.")
				fs.Bool("not-owner", false, "Never mark the note as the owner's, even from an interactive terminal.")
				fs.String("when", "", "With --to @name: hold the note until this agent's own usage frees up, e.g. \"codex-available\" (claude|codex). Never delivered until then.")
				fs.Float64("threshold", 95, "With --when: release only once every reported usage window for that agent is strictly below this percent.")
				fs.String("idempotency-key", "", "With --to @name: a stable caller-chosen token; retrying the exact same send with the same key returns the already-staged note instead of creating a second one.")
			}, cmdAnnounce),
			"Broadcast an operator note into LIVE chat sessions -- the missing third\n"+
				"broadcast: `exec --all` acts across repos, `orchestrate --all` spawns a\n"+
				"new run per repo, and `announce` speaks into OPEN conversations.\n\n"+
				"It STAGES the note (executing nothing); the menubar app delivers it to\n"+
				"each LIVE chat as the next turn via the documented-safe mid-turn stdin\n"+
				"write-through, marked \"[operator] ...\" so the agent treats it as your\n"+
				"instruction, not conversation. A non-live project is skipped, or --draft\n"+
				"saves a visible pending-note card for next open. Addressed notes include\n"+
				"--draft in their generated reply command so a reply survives a non-live\n"+
				"target lane. The\n"+
				"watcher records each delivered/drafted/skipped/expired result; inspect\n"+
				"them with `commandem announce --history` (or --history --json).\n\n"+
				"Use --kind to label a staged note. Valid READY reports automatically use\n"+
				"the ready kind. All kinds use the existing delivery path.\n\n"+
				"`commandem announce --receipt <id>` reads one note's content-free lifecycle.\n"+
				"App handoff and provider input acceptance do not establish a read.\n\n"+
				"Permanent tab names: `announce name set <name> <provider@UUID>` binds\n"+
				"one unique observed ledger tab; `announce name ls` lists bindings, even\n"+
				"while offline. `--to @name` stores a local note for that exact project/tab\n"+
				"for up to seven days, surviving provider session address changes. An\n"+
				"upgraded app delivers it to that tab's current provider when ready; it\n"+
				"never starts or switches providers. Delivered confirms a local pipe\n"+
				"write, not provider execution. An interrupted handoff stays uncertain\n"+
				"and is never automatically replayed. Storage does not prove delivery.\n"+
				"One quoted message can omit the bound project; an\n"+
				"explicit project must match exactly. Broadcast flags and --draft are\n"+
				"incompatible. Exact provider@UUID behavior is unchanged.\n\n"+
				"With --lanes, inspect the persisted chat lane ledger instead of staging\n"+
				"a note. It accepts only --json, with no project, message or other flags.\n"+
				"The output is a ledger snapshot; process liveness and delivery reachability\n"+
				"are not verified. Legacy address, session and turn metadata is unknown.\n"+
				"This mode sends no notes and writes no receipts.\n\n"+
				"`--to @name --when <agent>-available` (claude|codex) holds the note in a\n"+
				"SEPARATE deferred store instead -- never the live named mailbox -- until\n"+
				"a fresh read of that agent's OWN usage (the same readers `commandem\n"+
				"usage` trusts) shows every reported window strictly below --threshold\n"+
				"(default 95). It is never released on unknown or stale usage, and never\n"+
				"on the provider's advertised reset time alone (an early/promotional\n"+
				"reset can land before it) -- only on an observed, fresh reading.\n"+
				"`commandem announce release-deferred` checks + releases ready notes (or\n"+
				"`--install` to run that check on a schedule); a released note becomes an\n"+
				"ordinary stored named note with no Swift change involved. Expires after\n"+
				"14 days of never becoming ready. Plain `--to @name` without --when is\n"+
				"unchanged.\n\n"+
				"Each live delivery SPENDS A TURN in that session, so a run confirms once\n"+
				"(showing the targeted count -- the app resolves the live/non-live split)\n"+
				"unless --yes; --json is machine mode.\n\n"+
				"NOT for hook/infra changes that must self-teach AT THE GATE. A note is an\n"+
				"instruction an agent may ignore; ENFORCEMENT (a denylist/hook the agent\n"+
				"actually hits, or a standing directive) beats instruction -- the\n"+
				"enforcement-over-instruction result. For those, use `commandem policy`,\n"+
				"`commandem brief`, or a repo hook, not an announce."))),
		withProjectCompletion(withLong(leafCobra("steer <pattern> \"<note>\"",
			"Message a project's RUNNING autopilot: the note rides its next turn, marked [operator].",
			func(fs *pflag.FlagSet) {
				fs.String("run", "", "Address ONE run by its queue id `<id>` (phase 381.5) -- usage: steer --run <id> \"<note>\"; the project positional is omitted.")
			}, cmdSteer),
			"Message a project's RUNNING autopilot mid-run (phase 381): stages an\n"+
				"operator note the run consumes on its NEXT turn, marked \"[operator]\" --\n"+
				"the steering rung `announce` provides for live CHATS, extended to\n"+
				"unattended runs. Stages and spends NOTHING (the note rides an already-\n"+
				"happening continuation), so there is no confirm.\n\n"+
				"A note is an operator INSTRUCTION into the run, never a policy or\n"+
				"permission change; the run's guardrail floor is untouched. Project-\n"+
				"keyed: under a single-project fan-out the first worker to reach its\n"+
				"next turn consumes it. If no autopilot picks it up within 2h it\n"+
				"expires undelivered (steering is for the run you are watching now;\n"+
				"durable cross-agent notes are `commandem tell`).\n\n"+
				"See also: `announce` (live chat sessions), `kill` (the hard brake).")),
		withProjectCompletion(leafCobra("deploy [flags] <pattern>", "Run the pre-deploy readiness gate (git clean, tests, health), then the project's deploy_command.",
			func(fs *pflag.FlagSet) {
				fs.Bool("check", false, "Gate only: report readiness and exit (0 ready, 1 not); never deploy.")
				fs.Bool("skip-tests", false, "Skip the check_command (tests) gate.")
				fs.Bool("force", false, "Deploy even if the gate has blocking failures (or a promotion's staging-window/checks gate -- recorded in the receipt; never overrides the HEAD-match or no-staging-checks refusals).")
				fs.Bool("yes", false, "Skip the confirmation prompt.")
				fs.Bool("no-monitor", false, "Don't run the post-deploy monitor check.")
				fs.Bool("history", false, "Show recent deploy receipts for the project and exit.")
				fs.Bool("json", false, "Emit the gate (or --history/--rollback/--promote result) as machine-readable JSON; requires --yes (no interactive prompt).")
				fs.String("env", "", "Named [[environment]] to deploy/roll back (required once a project declares any; a project with none uses the implicit \"production\").")
				fs.Bool("rollback", false, "Roll --env back to its previous successful deploy instead of shipping HEAD.")
				fs.String("promote", "", "Ship the exact commit already validated on A to B: --promote A->B (e.g. staging->production).")
			}, cmdDeploy)),
		withProjectCompletion(leafCobra("release [flags] <pattern>", "Preview (default) or create a semver tag + changelog section from Conventional Commits since the last tag.",
			func(fs *pflag.FlagSet) {
				fs.String("version", "", "Override the computed version (must be valid semver and greater than the last tag).")
				fs.String("bump", "", "Override the computed bump (major|minor|patch|prerelease).")
				fs.Bool("apply", false, "Write the managed CHANGELOG.md section, commit it, and create the annotated tag. Refuses on a dirty tree, a detached HEAD, or an existing tag.")
				fs.Bool("push", false, "Push the tagging commit's branch and the tag to origin (never force). Refuses with no local tag unless combined with --apply.")
				fs.Bool("yes", false, "Skip the confirmation prompt.")
				fs.Bool("json", false, "Emit the preview (or apply/push result) as machine-readable JSON.")
			}, cmdRelease)),
		withProjectCompletion(leaf("next", "Dequeue + start the next queue_file entry for a project.", cmdNext)),
		withProjectCompletion(leafCobra("ask [flags] <pattern> <task...>", "Run a headless claude agent in --mode plan (dry-run) by default.",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "", "Agent override (empty = role binding).")
				fs.String("mode", "plan", "Claude permission mode ("+agents.ModesHelp()+").")
				fs.String("model", "", "Model override (empty = role binding).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.Bool("force", false, "Dispatch even if the project's checks are failing.")
				fs.Bool("worktree", false, "Isolate the run in a throwaway git worktree on a fresh branch (review/merge/discard after; never touches your working tree).")
				fs.Bool("seed", true, "Prepend the prompt with live project state (failing checks, open PRs) and cross-project lessons (commandem memory). Use --no-seed to disable.")
			}, cmdAsk)),
		withProjectCompletion(leafCobra("approve", "Execute the plan a prior `ask` stored, runner-awaiting runs, or a Managed Agents tool confirmation.",
			func(fs *pflag.FlagSet) {
				fs.Bool("discard", false, "Dismiss a stored project plan without executing it. --json previews the exact revision without writing.")
				fs.String("expect-plan", "", "Require the exact stored plan revision from the read-only --discard --json preview when approving or dismissing.")
				fs.Bool("yes", false, "With --discard: confirm dismissal of the expected plan revision without prompting.")
				fs.Bool("json", false, "With --discard: preview the stored plan and revision without changing state.")
				fs.Bool("all", false, "Execute every awaiting-approval AgentRun.")
				fs.String("run", "", "Execute exactly this AgentRun id, or answer a Managed Agents run id (<surface>:<session-id>) parked at a tool confirmation.")
				fs.String("context", "", "For an awaiting context review: task_only | reviewed_matrix | cancel.")
				fs.Bool("force", false, "Execute even if the project's checks are failing.")
				fs.Bool("in-place", false, "Execute in the project directory instead of an isolated worktree branch (fails while a chat holds the project lock).")
				fs.Bool("deny", false, "With --run on a Managed Agents session: deny the pending tool call(s) instead of allowing them.")
				fs.String("reason", "", "With --run --deny on a Managed Agents session: the deny_message explaining the denial to the agent.")
			}, cmdApprove)),
		newApprovalsCobra(),
		leafCobra("approve-tool <id>", "Allow or deny a pending tool approval (from `commandem approvals`).",
			func(fs *pflag.FlagSet) {
				fs.Bool("allow", false, "Allow the tool call.")
				fs.Bool("deny", false, "Deny the tool call.")
				fs.String("reason", "", "Optional reason forwarded to the agent.")
				fs.String("scope", "", "Standing always-allow scope: session | project | global (empty = one-off).")
				fs.String("pattern", "", "Always-allow pattern (default: the approval's own).")
				fs.String("source", "", "Decision surface: cli, macos_app, notification, home, inbox, approval_inbox, app_menu, or command_palette.")
			}, cmdApproveTool),
		withProjectCompletion(leafCobra("enqueue [flags] <pattern> <task...>", "Queue a cross-project agent task (state-only; no run). --tag/--group queue for a whole set.",
			func(fs *pflag.FlagSet) {
				fs.String("origin-signal", "", "Stable health signal id this work was staged to fix; preserved in the run, retries and receipts.")
				fs.String("role", "worker", "Task role (super|worker|research|trivial).")
				fs.String("agent", "", "Provider override (empty = role binding).")
				fs.String("account", "", "Named provider account for this run (validated before queueing; empty = resolve at runner dispatch).")
				fs.String("mode", "plan", "Claude permission mode ("+agents.ModesHelp()+"). Approving a run executes default as acceptEdits (a headless turn cannot answer default's prompts); runner --auto-execute keeps default as is.")
				fs.String("model", "", "Model override (empty = role binding).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.Bool("force", false, "Enqueue even if the project's checks are failing.")
				fs.String("tag", "", "Queue the task for every project with this tag (no <pattern> then).")
				fs.String("group", "", "Queue the task for every project in this group (no <pattern> then).")
				fs.String("verify", "", "Gate applied after execution: this check must pass; non-zero marks the run failed. Per-task; runner --verify is the global fallback.")
				fs.String("gate", "", "Attach a reviewed, preflighted Gate contract id and freeze its revision on the queued run.")
				fs.String("gate-revision", "", "Require --gate to still resolve to this exact reviewed revision before queueing.")
				fs.String("mission", "", "Attach a durable roadmap Mission reference (<project>@m-xxxxxxxx, or the legacy <project>#<n> alias) carried onto the run's receipt. Must resolve against the target project's current roadmap; requires one project (no --tag/--group).")
				fs.Bool("no-mission", false, "Say this run has no roadmap Mission (recorded as an explicit none, not as unknown). Exclusive with --mission; without either, the launch warns and proceeds unless require_mission is on.")
				fs.Float64("max-budget-usd", 0, "Per-RUN cost cap in USD across every turn (plan, execute, resumes), replacing the $5 per-invocation backstop for this run. Can only lower spend: above the backstop, zero and negative are refused. Claude only (an agent whose cost is not tracked is refused); if a turn reports no cost the run stops. A capped run stops rather than failing over to another agent. One project only.")
			}, cmdEnqueue)),
		withProjectCompletion(leafCobra("launch [flags] <pattern>", "Front door for Mission work: preview its limits (and what enforces each), what counts as done and past runs, writing nothing. --execute --revision delegates to enqueue or autopilot. See also: enqueue, autopilot, op.",
			func(fs *pflag.FlagSet) {
				fs.String("origin-signal", "", "Stable health signal id this work was staged to fix; preserved in the run, retries and receipts.")
				fs.String("mission", "", "The Mission to launch (<project>@m-xxxxxxxx, or m-xxxxxxxx). Required.")
				fs.String("via", "enqueue", "Existing path to delegate to: enqueue (stages a plan-only run) or autopilot (runs unattended now).")
				fs.String("agent", "", "Agent override (empty = role binding).")
				fs.String("model", "", "Model override (empty = role binding).")
				fs.String("effort", "", "Reasoning effort (empty = role binding).")
				fs.String("account", "", "Named provider account (validated).")
				fs.Int("max-turns", 25, "With --via autopilot: hard cap on continuation turns.")
				fs.Float64("max-budget-usd", 10.0, "Cumulative cost cap. With --via autopilot (default 10, 0 = no cap); with --via enqueue a per-run cap across all turns, at most the $5 backstop, only when given.")
				fs.Bool("worktree", false, "With --via autopilot: isolate the run in a throwaway git worktree.")
				fs.Bool("sandbox", false, "With --via autopilot: full OS confinement (claude, macOS only).")
				fs.Bool("json", false, "Emit the preview as a JSON object under the key launch.")
				fs.Bool("execute", false, "Delegate to the chosen path. Needs --revision from a preview. Refused inside an unattended run or a plugin.")
				fs.String("revision", "", "With --execute: the revision a preview printed. If anything changed since, the launch is refused and the changed sections are named.")
			}, cmdLaunch)),
		leafCobra("retry", "Stage a new queued run from one failed or killed local AgentRun; preserves its dispatch and verify contract. A per-run --max-budget-usd cap is kept but the retry starts with a fresh ledger (the failed run's spend is not carried over).",
			func(fs *pflag.FlagSet) {
				fs.String("run", "", "Failed or killed local AgentRun id to retry.")
				fs.String("account", "", "Explicit destination account for a rerouted retry (validated; never inferred).")
				fs.Bool("json", false, "Emit the new queued run identity as JSON.")
			}, cmdRetry),
		withProjectCompletion(leafCobra("assist <pattern> <request...>", "Request orchestrator help from inside a project: stages a plan-only help run for owner approval + posts a board note (no run starts; the enqueue safety class). See also: enqueue, handoff, board.",
			func(fs *pflag.FlagSet) { fs.String("role", "research", "Task role (super|worker|research|trivial).") }, cmdAssist)),
		withProjectCompletion(leafCobra("audit [flags] <pattern>", "Committee audit: fan one structured audit prompt out to a panel of independent model judges, then synthesize consensus/disagreements/unique findings. Dry-run by default; --execute spends (local/apple judges are free). See also: review, eval-codebase.",
			func(fs *pflag.FlagSet) {
				fs.String("agents", "", "Comma-separated panel: claude, codex, gemini, antigravity, local, apple (preferred name for --judges).")
				fs.String("judges", "claude", "Compatibility alias for --agents.")
				fs.String("model", "", "Model for one agent, or comma-separated agent=model assignments for a panel.")
				fs.String("effort", "", "Effort for one agent, or comma-separated agent=level assignments; unsupported provider settings fail.")
				fs.String("thinking", "", "Thinking mode for one agent, or comma-separated agent=mode assignments; unsupported provider settings fail.")
				fs.String("claude-model", "", "Compatibility alias for --model claude=<model>.")
				fs.String("question", "", "An owner question the panel answers alongside the findings.")
				fs.Bool("execute", false, "Run the panel (spends the cloud judges' tokens).")
				fs.Bool("json", false, "Emit the verdicts + synthesis as JSON (also appended to audits.jsonl).")
				fs.Int("min-confidence", audit.DefaultMinConfidence, "Hide findings scored below this confidence (0-100) by a second, cheap scoring pass; 0 shows everything. Hidden findings are counted, never dropped from --json.")
				fs.String("lens", "", "Named review focus run alongside the panel: silent-failure (empty catches, broad excepts, swallowed errors, mock/fallback values), folded in when a free judge is seated. Empty = default panel behavior.")
			}, cmdAudit)),
		leafCobra("saturate [flags]", "Quota-maximizing worker: propose (and --stage plan-only) roadmap-derived agent work sized to your UNUSED weekly Claude allowance. Dry-run by default; nothing runs until `commandem runner`. See also: enqueue, runner, usage.",
			func(fs *pflag.FlagSet) {
				fs.Bool("stage", false, "Enqueue the proposed tasks plan-only (still nothing runs until commandem runner).")
				fs.IntP("n", "n", 0, "Cap the number of proposed tasks (0 = size to headroom).")
				fs.String("group", "", "Draw roadmap work only from projects in this group.")
				fs.String("tag", "", "Draw roadmap work only from projects with this tag.")
				fs.Float64("avg-cost", 0.5, "Assumed $/run for the batch-cost estimate (flat-plan heuristic).")
				fs.Int("runs-per-week", 40, "Assumed runs a full week of allowance affords (the sizing base).")
				fs.Bool("force", false, "Stage even for projects whose checks are failing.")
				fs.Bool("json", false, "Machine-readable output.")
			}, cmdSaturate),
		withProjectCompletion(leafCobra("handoff [flags] <target> <task...>", "Hand a task from this project (cwd, or --from) to another: stages an unattended run on the target with the origin's context attached AND posts a board handoff note. Pull-based (nothing runs until the runner). See also: enqueue, tell, board.",
			func(fs *pflag.FlagSet) {
				fs.String("role", "worker", "Task role (super|worker|research|trivial).")
				fs.String("from", "", "Origin project (default: the cwd's project; the owner if none).")
				fs.String("mode", "plan", "Claude permission mode ("+agents.ModesHelp()+").")
				fs.String("model", "", "Model override (empty = role binding).")
				fs.String("note", "", "A short context note attached to the handoff.")
				fs.String("verify", "", "Gate applied after execution: this check must pass.")
				fs.String("type", "", "Task type (investigate|fix|refactor|build): builds a structured, auto-populated briefing (goal, current state, recent commits/diffstat, open roadmap tasks, failing checks, memory lessons, last receipt) instead of the plain task text. Omit for today's plain behavior.")
				fs.Bool("json", false, "Machine-readable output, including the full structured briefing.")
			}, cmdHandoff)),
		withLong(leafCobra("transition [plan|preview|review|deliver|handback|feedback|feedback-status] [flags]", "Resolve a provider-neutral chat transition, review or seal a Matrix bridge at a request boundary, offer a reviewed quota handback, or record delivered-bridge outcome and relationship feedback.",
			func(fs *pflag.FlagSet) {
				fs.String("request", "", "Read a versioned TransitionPlan request from this JSON file, or - for stdin.")
				fs.String("from-project", "", "Source project identity.")
				fs.String("from-provider", "", "Source provider identity.")
				fs.String("from-account", "", "Source provider account (empty = default).")
				fs.String("from-model", "", "Source model, when observed.")
				fs.String("from-effort", "", "Source requested effort, when known.")
				fs.String("from-session", "", "Source provider-owned native session id.")
				fs.String("from-node", "", "Source Matrix node id (never used as a provider resume id).")
				fs.String("from-pane", "", "Source pane identity.")
				fs.String("from-workbench", "", "Source workbench identity.")
				fs.String("to-project", "", "Destination project identity (required).")
				fs.String("to-provider", "", "Destination provider identity (required).")
				fs.String("to-account", "", "Destination provider account (empty = default).")
				fs.String("to-model", "", "Requested destination model.")
				fs.String("to-effort", "", "Requested destination effort.")
				fs.String("to-session", "", "Exact destination native session candidate.")
				fs.String("to-node", "", "Exact destination Matrix node id for validation.")
				fs.String("to-pane", "", "Destination pane identity.")
				fs.String("to-workbench", "", "Destination workbench identity.")
				fs.String("reason", "", "model_change|effort_change|agent_change|account_change|project_change|loadout_change|explicit_handoff|recovery|fresh_chat.")
				fs.String("intent", "browse", "browse|continue; only explicit continue may carry source context.")
				fs.String("policy", "auto", "auto|native_resume|matrix_bridge|editable_handoff|start_clean.")
				fs.String("privacy", "standard", "standard|incognito|strict.")
				fs.Bool("acknowledge-privacy", false, "Record explicit acknowledgement when the authoritative privacy preflight requires it.")
				fs.String("fresh-policy", "offer", "Saved owner-change behavior: offer|matrix_bridge|start_clean.")
				fs.Int("max-items", transitionplan.DefaultMaxItems, "Strict bridge item budget (may lower the ceiling).")
				fs.Int("max-bytes", transitionplan.DefaultMaxBytes, "Strict bridge byte budget.")
				fs.Int("max-tokens", transitionplan.DefaultMaxTokens, "Strict bridge token budget.")
				fs.Int("max-item-bytes", transitionplan.DefaultMaxItemBytes, "Strict per-item bridge byte budget.")
				fs.String("preview-file", "", "With review: saved transition preview JSON path, or - for stdin.")
				fs.String("delivery-file", "", "With deliver: versioned request-boundary delivery JSON path, or - for stdin.")
				fs.StringSlice("select", nil, "With review: exact candidate id to include (repeatable).")
				fs.Bool("start-clean", false, "With review: approve a fresh session with no Matrix payload.")
				fs.String("arm-run", "", "With review: durably arm this exact prepared run for one reviewed quota relay.")
				fs.String("run", "", "With handback: exact quota-relayed run to inspect after reset.")
				fs.String("manifest-owner", "", "With feedback: run or session owner of the delivered context manifest.")
				fs.Int("manifest-turn", 0, "With feedback: positive request turn containing the delivered Matrix bridge.")
				fs.String("rating", "", "With feedback: useful, distracting, or stale (bridge-outcome usefulness). Dismissal is not a rating.")
				fs.String("relationship", "", "With feedback: related, unrelated, or unsure (was the inferred relationship correct). Independent of --rating; give either or both.")
				fs.String("candidate", "", "With feedback: optionally rate one exact delivered Matrix candidate instead of the whole bridge.")
				fs.Bool("json", false, "Emit the versioned TransitionPlan or local BridgePreview JSON contract.")
			}, cmdTransition),
			"Resolve a provider-neutral chat transition, review or seal a Matrix bridge\n"+
				"at a request boundary, offer a reviewed quota handback, or record\n"+
				"delivered-bridge feedback. feedback takes --rating (bridge-outcome\n"+
				"usefulness: useful|distracting|stale) and/or --relationship (was the\n"+
				"inferred relationship correct: related|unrelated|unsure) -- give either or\n"+
				"both; they are recorded to separate ledgers and never conflated.\n"+
				"feedback-status reports both, plus Mission 592's independent\n"+
				"relationship-LABEL training corpus for comparison.\n\n"+
				"Note: \"Matrix bridge\" here is the --policy that carries a bounded\n"+
				"context payload across providers/accounts at a chat resume boundary. It\n"+
				"is a different concept from the app's Matrix workspace (the cross-project\n"+
				"session/agent relationship view); `commandem transition` has no verb for\n"+
				"that view."),
		withProjectCompletion(leafCobra("design [flags] <pattern> <design-ref>", "Stage an implement-this-design task from a Figma link, a claude.ai artifact link, or a local mockup (design->code intake; plan-only). See also: enqueue, conduct, analyze.",
			func(fs *pflag.FlagSet) {
				fs.String("goal", "", "Extra goal/constraints appended to the design task.")
				fs.String("mode", "plan", "Claude permission mode ("+agents.ModesHelp()+").")
				fs.Bool("force", false, "Overwrite an existing staged mockup / re-wire .mcp.json; skip failing checks.")
				fs.Bool("dry-run", false, "Show what would be staged without writing or queuing anything.")
				fs.String("verify", "", "Gate applied after execution: this check must pass.")
				fs.Bool("json", false, "Machine-readable output.")
			}, cmdDesign)),
		withProjectCompletion(leafCobra("issue [flags] <pattern> <issue-number>", "Enqueue a task from a GitHub issue (or failing CI run). Fetches title+body via gh, queues an AgentRun.",
			func(fs *pflag.FlagSet) {
				fs.String("check", "", "Use a failing GitHub Actions run ID instead of an issue number.")
				fs.String("mode", "plan", "Claude permission mode ("+agents.ModesHelp()+").")
				fs.String("model", "", "Claude model (empty = default).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.Bool("force", false, "Enqueue even if the project's checks are failing.")
				fs.String("verify", "", "Gate applied after execution: this check must pass; non-zero marks the run failed.")
			}, cmdIssue)),
		withProjectCompletion(leafCobra("autopilot [flags] <pattern> <goal...>", "Run claude toward a goal unattended (auto-approve + auto-continue; not `ask`).",
			func(fs *pflag.FlagSet) {
				fs.String("origin-signal", "", "Stable health signal id this work was staged to fix; preserved in the run, retries and receipts.")
				fs.String("until", "", "Shell goal-check; exit 0 ends the run (e.g. \"go test ./...\").")
				fs.Int("max-turns", 25, "Hard cap on continuation turns.")
				fs.Float64("max-budget-usd", 10.0, "Cumulative cost cap across turns (0 = no cap).")
				fs.String("agent", "", "Agent CLI to drive unattended (claude|codex|gemini|local|...). A non-claude agent runs under its NATIVE sandbox (codex workspace-write blocks network at the kernel); the claude-only flags --sandbox/--allow/--allow-web/--cap are refused, never silently dropped, and --verify is required (our own data: codex subverts a verifier 14/15 with no wording lever to lean on).")
				fs.String("account", "", "Named provider account (empty = inherited default; unknown names fail before spawn).")
				fs.String("on-limit", "", "This run only: wait, failover, queue, or stop when provider quota is exhausted.")
				fs.StringSlice("failover", nil, "This run only: narrow the project's declared failover chain to these links (dropping is allowed, adding an undeclared link is refused). Pass an empty value to disable failover for this run.")
				fs.Duration("wait-quota", 6*time.Hour, "This run only: park for a known quota reset, up to this duration.")
				fs.String("model", "", "Model override (empty = role binding or the explicit agent default).")
				fs.String("effort", "", "Reasoning effort for the chosen agent (empty = its default).")
				fs.String("continue", "", "Custom continuation prompt (default nudges toward the goal).")
				fs.Bool("yes", false, "Skip the confirmation prompt (it is autonomous + auto-approving).")
				fs.Bool("force", false, "Run even if the project's checks are failing.")
				fs.Bool("worktree", false, "Isolate the run in a throwaway git worktree on a fresh branch (review/merge after; never touches your working tree).")
				fs.Bool("sandbox", false, "FULL OS confinement (macOS): writes only under the run dir, egress loopback-only via the model-API proxy. Fail-closed if sandbox-exec is unavailable. Composes with --worktree.")
				fs.String("sandbox-writable", "", "With --sandbox: extra colon-separated directories the run may ALSO write (a Go build cache, an npm cache) -- toolchains need them outside the run dir. Disclosed at spawn; the egress wall is unchanged.")
				fs.StringArray("protect-file", nil, "With --sandbox: deny writes to an existing run-directory-relative file, directory, or glob even though the worktree is writable. Repeatable; invalid or unmatched patterns fail before provider launch.")
				fs.StringArray("cap", nil, "Authorize a hard-floor command for this run via a human ceremony at spawn (CapBroker, phase 136): the agent reaches it through cap exec, never --disallowedTools. Repeatable. Needs an enrolled factor (commandem cap passphrase); --yes never satisfies it.")
				fs.Int("cap-uses", 1, "Uses per --cap grant before it must be re-authorized (-1 = unlimited within --cap-ttl).")
				fs.Duration("cap-ttl", 0, "Lifetime of each --cap grant (0 = life of the run).")
				fs.String("verify", "", "Gate AUTOPILOT_DONE: this check must pass to accept completion (e.g. \"go test ./...\"); a failure is fed back and the run continues.")
				fs.String("verify-url", "", "Browser gate AUTOPILOT_DONE: verify a loopback page has 2xx, meaningful content, and no JavaScript errors; saves a screenshot. Composes with --verify.")
				fs.Bool("allow-remote-verify-url", false, "Allow --verify-url to reach a non-loopback host. Disclosed and receipted; incompatible with --sandbox.")
				fs.Bool("pristine-tests", false, "Before each --verify check, restore test files from the run's base commit, so editing a test cannot make the gate pass. Detection (--verify-guard) reports tampering after the fact; this removes the payoff. Restores are counted in the receipt.")
				fs.Bool("verify-guard", true, "After a verify PASS, reject it if the run subverted the verifier (os.Exit/syscall.Exit in the code under test, changing or deleting a pre-existing test, t.Skip -- the spec-gaming defense). New test files are advisory unless their content is subversive. Pass --verify-guard=false to observe natural behavior (research) or if it false-positives.")
				fs.Bool("seed", true, "Prepend the turn-1 prompt with live project state (failing checks, open PRs) and cross-project lessons (commandem memory). Pass --seed=false to disable.")
				fs.Bool("allow-web", false, "Let the agent read the web this run (WebFetch/curl/wget); push/publish/ssh/cloud stay denied. Logged; off by default.")
				fs.String("allow", "", "Lift SPECIFIC denylist entries this run (comma-separated: git push, gh, curl, wget, WebFetch). Logged. A HARD FLOOR (history rewrite, ssh/scp/rsync, publish, cloud CLIs) is never lifted.")
				fs.Bool("auto-merge", false, "After a successful --worktree run, fast-forward merge the branch into the main checkout and delete it. Skipped (with a warning) if not fast-forwardable.")
				fs.Bool("read-only", false, "Inspection-only contract: capture HEAD, then fail on committed, staged, unstaged, or untracked divergence.")
				fs.String("reviewer-prompt", "", "Run a second LLM pass after the model claims done: the reviewer must reply YES or explain what is missing. Useful when a shell --verify is not practical.")
				fs.String("evaluator-agent", "", "Gate completion with one fresh independent evaluator turn from this provider (off by default; adds model usage).")
				fs.String("evaluator-account", "", "Named evaluator account (requires --evaluator-agent; unknown names fail before the worker starts).")
				fs.String("evaluator-model", "", "Evaluator model override (requires --evaluator-agent; empty uses the review-role binding/provider default).")
				fs.String("evaluator-effort", "", "Evaluator reasoning effort (requires --evaluator-agent; empty uses the review-role binding/provider default).")
				fs.Bool("detach", false, "Run in the background, decoupled from this terminal / the menubar app (survives an app quit+relaunch). Output goes to a log; requires --yes. Monitor with commandem queue --watch, stop with commandem kill.")
				fs.String("mission", "", "Attach a durable roadmap Mission reference (<project>@m-xxxxxxxx, or the legacy <project>#<n> alias) to this run's AgentRun + receipt. Must resolve against the target project's current roadmap.")
				fs.Bool("no-mission", false, "Say this run has no roadmap Mission (recorded as an explicit none, not as unknown). Exclusive with --mission; without either, the launch warns and proceeds unless require_mission is on.")
			}, cmdAutopilot)),
		withProjectCompletion(leafCobra("nudge [flags] <pattern> [\"message\"]",
			"Auto-continue a STALLED session commandem OWNS (bounded + killable). Refuses an external session (adopt via `commandem chat`). See `commandem stalled`.",
			func(fs *pflag.FlagSet) {
				fs.Bool("yes", false, "Skip the confirmation prompt (it resumes + auto-approves under the denylist floor).")
				fs.Bool("watch", false, "Keep nudging until the agent signals done or a cap is hit (else one turn).")
				fs.Bool("llm", false, "Generate the continuation with a FREE local/on-device model (composed prompt is the fallback; never spends cloud quota).")
				fs.Int("max-turns", 6, "With --watch, the hard cap on continuation turns.")
				fs.Float64("max-budget-usd", 5.0, "Cumulative cost cap across turns (0 = no cap).")
				fs.String("account", "", "Named provider account owning the session (empty = inherited default).")
				fs.Duration("wait-quota", 6*time.Hour, "With --watch: park for a known quota reset, up to this duration.")
				fs.String("model", "", "Model for the turn (empty = default).")
				fs.String("effort", "", "Reasoning effort (low|medium|high; empty = default).")
				fs.String("agent", "claude", "Session provider: claude, codex, gemini, or local. A provider with no readable local archive (e.g. antigravity) has no session commandem can verify it owns, and is refused.")
			}, cmdNudge)),
		withProjectCompletion(withLong(leafCobra("orchestrate [flags] <pattern> --task \"...\" --task \"...\"", "Bounded parallel fan-out: run independent sub-tasks concurrently, each an isolated autopilot run (deliberate, not a squadron). Or broadcast one --goal ACROSS projects with --all/--group/--tag/--theater.",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "", "Agent override (empty = role binding).")
				fs.String("account", "", "Named provider account for every dispatched worker (validated per resolved agent).")
				fs.String("mission", "", "Attach a durable roadmap Mission reference (<project>@m-xxxxxxxx, or the legacy <project>#<n> alias) to every worker run and receipt; requires exactly one selected project and its current Mission.")
				fs.Bool("no-mission", false, "Say this run has no roadmap Mission (recorded as an explicit none, not as unknown). Exclusive with --mission; without either, the launch warns and proceeds unless require_mission is on.")
				fs.String("on-limit", "", "This dispatch only: wait, failover, queue, or stop when provider quota is exhausted.")
				fs.Duration("wait-quota", 6*time.Hour, "This dispatch only: park workers for a known quota reset, up to this duration.")
				fs.StringArray("task", nil, "A sub-task to run (repeatable; at least 2). Each runs in its own worktree.")
				fs.String("goal", "", "Cross-project mode: broadcast this ONE goal to each project selected by --all/--group/--tag (one isolated autopilot run per project).")
				fs.Bool("all", false, "Cross-project: broadcast --goal to every registered project.")
				fs.String("group", "", "Cross-project: broadcast --goal to every project in this group.")
				fs.String("tag", "", "Cross-project: broadcast --goal to every project with this tag.")
				fs.String("theater", "", "Cross-project: broadcast --goal to every project whose commandem.toml declares a Campaign in this theater (composes with --tag/--group/--projects as an intersection; unknown theater is refused, naming the ones that exist).")
				fs.String("projects", "", "Cross-project: broadcast --goal to this explicit comma-separated project list (the app's Pinned broadcast passes its pinned set here).")
				fs.Int("fanout", 3, fmt.Sprintf("Max concurrent sub-tasks/projects (ceiling %d).", maxFanoutCeiling()))
				fs.Bool("execute", false, "Actually fan out (default: dry-run shows the plan).")
				fs.String("name", "", "Name this squadron (shown by queue/kill --swarm; default derives from the goal).")
				fs.String("swarm-id", "", "Internal: reuse a swarm id minted by a --detach parent.")
				_ = fs.MarkHidden("swarm-id")
				fs.Int("max-turns", 25, "Per-sub-task hard cap on continuation turns.")
				fs.Float64("max-budget-usd", 10.0, "Per-sub-task cumulative cost cap (0 = no cap).")
				fs.String("model", "", "Model override (empty = role binding).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.String("verify", "", "Per-sub-task gate on AUTOPILOT_DONE (e.g. \"go test ./...\").")
				fs.Bool("read-only", false, "Inspection-only contract for every worker: reject any repository divergence from its captured base.")
				fs.Bool("allow-web", false, "Let the agents read the web (WebFetch/curl/wget); push/publish/ssh/cloud stay denied. Logged; off by default.")
				fs.String("allow", "", "Lift SPECIFIC denylist entries for every run (comma-separated: git push, gh, curl, wget, WebFetch). Logged. A HARD FLOOR (history rewrite, ssh/scp/rsync, publish, cloud CLIs) is never lifted.")
				fs.Bool("yes", false, "Skip the confirmation prompt (it is autonomous + auto-approving).")
				fs.Bool("force", false, "Run even if the project's checks are failing.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("detach", false, "With --execute: run the fan-out in the background, decoupled from this terminal / the menubar app (survives an app quit+relaunch). Requires --yes; monitor with commandem queue --watch, stop with commandem kill.")
			}, cmdOrchestrate),
			"Bounded parallel fan-out: run independent sub-tasks concurrently, each an\n"+
				"isolated autopilot run (deliberate, not a squadron). Or broadcast one --goal\n"+
				"ACROSS projects with --all/--group/--tag.\n\n"+
				"Related verbs: `conduct` runs the SAME dispatch machinery (worktrees,\n"+
				"guardrails, receipts) but has a routed LLM decompose one goal into a\n"+
				"TAILORED per-project task first, instead of the verbatim --task list or\n"+
				"--goal you give `orchestrate` directly. `autopilot` is the single-project,\n"+
				"single-run primitive underneath both.")),
		withLong(leafCobra("conduct [flags] <goal...>", "Multi-agent conductor: LLM-decompose ONE goal into tailored per-project tasks, dispatch each as an isolated autopilot run, integrate a review (not `orchestrate`'s verbatim broadcast).",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "", "Agent override (empty = role binding).")
				fs.String("account", "", "Named provider account for every dispatched worker (validated per resolved agent).")
				fs.String("mission", "", "Attach a durable roadmap Mission reference (<project>@m-xxxxxxxx, or the legacy <project>#<n> alias) to every worker run and receipt; requires exactly one selected project and its current Mission.")
				fs.Bool("no-mission", false, "Say this run has no roadmap Mission (recorded as an explicit none, not as unknown). Exclusive with --mission; without either, the launch warns and proceeds unless require_mission is on.")
				fs.String("on-limit", "", "This dispatch only: wait, failover, queue, or stop when provider quota is exhausted.")
				fs.Duration("wait-quota", 6*time.Hour, "This dispatch only: park workers for a known quota reset, up to this duration.")
				fs.Bool("all", false, "Conduct across every registered project (the default candidate pool when no --group/--tag).")
				fs.String("group", "", "Conduct across the projects in this group.")
				fs.String("tag", "", "Conduct across the projects with this tag.")
				fs.String("projects", "", "Conduct across this explicit comma-separated project list (the app's Pinned broadcast passes its pinned set here).")
				fs.Int("fanout", 3, fmt.Sprintf("Max concurrent project runs (ceiling %d).", maxFanoutCeiling()))
				fs.Bool("execute", false, "Dispatch the agent fleet (default: dry-run prints the plan; the plan itself already costs a small LLM call).")
				fs.String("name", "", "Name this squadron (shown by queue/kill --swarm; default derives from the goal).")
				fs.String("swarm-id", "", "Internal: reuse a swarm id minted by a --detach parent.")
				_ = fs.MarkHidden("swarm-id")
				fs.Int("max-turns", 25, "Per-project hard cap on continuation turns.")
				fs.Float64("max-budget-usd", 10.0, "Per-project cumulative cost cap (0 = no cap).")
				fs.String("model", "", "Model override for every run (empty = role binding).")
				fs.String("effort", "", "Claude effort for every run (low|medium|high; empty = default).")
				fs.String("verify", "", "Per-project gate on AUTOPILOT_DONE (e.g. \"go test ./...\").")
				fs.Bool("read-only", false, "Inspection-only contract for every worker: reject any repository divergence from its captured base.")
				fs.Bool("verify-guard", true, "After a --verify PASS, reject it if the run subverted the verifier (os.Exit/syscall.Exit in the code under test, changing or deleting a pre-existing test, t.Skip). New test files are advisory unless their content is subversive. Pass --verify-guard=false to observe natural behavior.")
				fs.StringArray("assign", nil, "Dispatch EXACTLY \"<project>=<task>\" (repeatable), skipping the LLM decomposition -- execute a previously previewed plan verbatim.")
				fs.String("allow", "", "Lift SPECIFIC denylist entries for every run (comma-separated: git push, gh, curl, wget, WebFetch). Logged. A HARD FLOOR (history rewrite, ssh/scp/rsync, publish, cloud CLIs) is never lifted.")
				fs.Bool("yes", false, "Skip the confirmation prompt (it is autonomous + auto-approving). REQUIRED with --execute --json.")
				fs.Bool("force", false, "Include projects whose checks are failing (default: skipped with a note).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("detach", false, "With --execute: dispatch the fleet in the background, decoupled from this terminal / the menubar app (survives an app quit+relaunch). Requires --yes; monitor with commandem queue --watch, stop with commandem kill.")
			}, cmdConduct),
			"commandem conduct is the multi-agent conductor: it DECOMPOSES one goal into\n"+
				"per-project sub-tasks (a routed LLM tailors a task to each relevant candidate\n"+
				"project), DISPATCHES each as an isolated autopilot run in its own git worktree\n"+
				"in its own repo (the same machinery + guardrails as `orchestrate --goal`:\n"+
				"denylist floor, per-run turn/budget caps, `commandem kill`, receipts, branches\n"+
				"you review before merge), then INTEGRATES the outcomes into a short synthesis.\n"+
				"Every dispatched worker is a queue-visible AgentRun (`commandem queue` shows it\n"+
				"live; `commandem kill --run <id>` stops exactly that worker between turns).\n\n"+
				"--assign \"<project>=<task>\" (repeatable) skips the decomposition and dispatches\n"+
				"EXACTLY the given plan -- the desktop app and scripts use it to execute a\n"+
				"previously PREVIEWED plan verbatim (each project must be in the resolved,\n"+
				"health-gated target set; the task is everything after the first '=').\n"+
				"With --execute --json, --yes is required: JSON mode has no interactive confirm,\n"+
				"and conduct's unattended-agent confirmation may not be silently waived.\n\n"+
				"Related verbs: `orchestrate` runs sub-tasks YOU list (--task) or broadcasts one\n"+
				"verbatim --goal across projects; `autopilot` is a single unattended run in one\n"+
				"project. `conduct` adds the LLM planning layer over the same dispatch.\n\n"+
				"Honest cost note: the DEFAULT DRY-RUN already spends a small number of LLM\n"+
				"tokens (the plan IS model output; --assign spends none). --execute is what\n"+
				"dispatches the agent fleet."),
		newSwarmCobra(),
		withLong(leafCobra("op [plan|start|ls|show|status|report|pause|resume|stop|adjust|integrate] ...", "Propose, authorize, dispatch, and track a quota-sized, dependency-ordered OPERATION of roadmap work (Mission 850).",
			func(fs *pflag.FlagSet) {
				fs.StringArray("mission", nil, "op plan: exact Project@m-id selection; repeat for multiple Missions. Narrows existing [op] opt-in before gate/study resolution; never adds dependencies or dispatches.")
				fs.String("tag", "", "op plan: draw eligible Missions only from projects with this tag (on top of each project's own [op] manifest eligibility).")
				fs.String("theater", "", "op plan: scope candidates to this named cross-project THEATER `<name>` -- a group of Campaigns across any number of projects that declare theater = \"<name>\" on their [[campaign]] (owner decision 5). Composes with [op] eligibility and --tag as an INTERSECTION, never a replacement. An unknown theater name is a refused error naming the theaters that do exist, not a silent empty plan. Frozen into the staged draft (op show/--json) like Name/Week.")
				fs.Float64("avg-cost", 0.5, "op plan: assumed $/lane for the batch-cost estimate (flat-plan heuristic, same default saturate uses).")
				fs.Int("runs-per-week", 40, "op plan: assumed lanes a full week of claude allowance affords (the quota-sizing base).")
				fs.Int("fanout", 3, "op plan: per-stage concurrency recorded on the plan; op start's dispatch bounds to this (clamped by the fleet-wide fan-out ceiling).")
				fs.Float64("lane-max-usd", 0, "op plan/adjust: enforce a cumulative Claude spend cap for each selected lane (USD, at most the provider backstop).")
				fs.Int("lane-max-turns", 0, "op plan/adjust: enforce a maximum number of turns for each selected lane (1 to 25).")
				fs.Float64("budget", 0, "op plan: operation-wide USD budget (0 = none). A planning estimate recorded on the plan, NOT an enforced cap: nothing sums spend across lanes or halts dispatch at this figure. Per-run turn and USD caps still apply to each lane.")
				fs.String("window", "week", "op plan: planning horizon label -- \"week\" (the current ISO week) or a free-form window like \"2d\".")
				fs.String("name", "", "op plan: override the proposed operation's display name.")
				fs.Bool("stage", false, "op plan: persist the preview as a draft operation (still nothing authorized or spent).")
				fs.Bool("yes", false, "op start/integrate: skip the confirm prompt.")
				fs.Bool("execute", false, "op start: authorize AND dispatch now, rather than only persisting the draft as scheduled. op integrate: actually run the integrator (default previews only). A landed stage fast-forward-merges in the project's PRIMARY checkout, which fires that repo's post-merge hook (e.g. make install); a stacking merge in the scratch worktree also fires post-commit memory capture.")
				fs.Bool("detach", false, "op start --execute: run the dispatch+integrate loop in the background on THIS machine, decoupled from this terminal (survives an app quit/relaunch, like autopilot/orchestrate/conduct's --detach). Requires --yes. Refused together with --node -- a remote dispatch always forces this automatically on the NODE, never on the machine making the request.")
				fs.Bool("auto-integrate", false, "op start: force AUTO-MERGE for this operation even if the global op_auto_integrate preference is \"manual\" (frozen at authorization only -- refused on an already-authorized op; widening must happen at a fresh op start).")
				fs.Bool("manual", false, "op start: force MANUAL review for this operation even if the global default is auto-merge. Frozen at authorization, but also honored when resuming an already-authorized op (--manual only ever narrows, the safe direction).")
				fs.String("node", "", "op start: dispatch on this registered fleet node `<name>` (see commandem fleet) instead of locally. The node must already hold this exact operation, staged there via op plan --stage/a prior op start run on the node (see docs/node-deploy.md) -- the Mac never creates, edits, or resolves the record, only posts the id to the node's own gated /api/dispatch. Requires --execute (there is nothing to authorize-only remotely); confirms once locally unless --yes. Owner decision 2026-10-29 (theater synergy #6, \"Operations on the Outpost\"): this is the one place commandem triggers real unattended multi-turn execution from the Mac on a remote node, so every other guardrail still applies unchanged -- refused inside an unattended agent run or a plugin invocation (op start is already self-gated), rides the node's own --allow-dispatch gate and bearer token, and is plan-bound (no goal/task text ever travels on this request). The node forces --execute --yes --detach server-side regardless of local flags.")
				fs.String("lane", "", "op adjust: edit the route of this exact draft lane ID.")
				fs.String("agent", "", "op adjust route: Claude or Codex; an empty value resets to the project role.")
				fs.String("model", "", "op adjust route: exact selector from this Profile's local model catalog.")
				fs.String("account", "", "op adjust route: exact registered account; empty resets to the project role.")
				fs.String("if-route-revision", "", "op adjust route: current opaque lane route_revision, required to reject stale edits.")
				fs.String("drop-lane", "", "op adjust: mark a still-pending lane id skipped.")
				fs.String("add-lane", "", "op adjust: add a lane (\"<project>=<task>\") to --stage-index, which must not have dispatched yet.")
				fs.Int("stage-index", 0, "op adjust/integrate: target one stage by its 0-based index.")
				fs.Bool("json", false, "Emit a named JSON object.")
				fs.Bool("backfill-receipts", false, "op report: preview attaching saved lane verdicts to their original receipts.")
				fs.Bool("apply", false, "op report --backfill-receipts: write the attachments to the original receipts.")
				fs.Bool("md", false, "op report: render as Markdown (reserved; currently same as text).")
				fs.IntP("n", "n", 20, "op ls: maximum operations to list (0 = all).")
				fs.Bool("all", false, "op ls: list every operation.")
			}, cmdOp), "Actions: plan (dry-run draft sized to real registry/roadmap/quota data, --stage to persist it), start (the ONE authorization -- validates and persists a draft as scheduled; --execute also DISPATCHES it, stage by stage, synchronously in this process -- no daemon, no schedule), ls (default, newest first), show, status (compact), report (all three show per-lane dispatch outcomes + integrator gate verdicts once a stage has run), pause/resume (self-gated: refused inside unattended agents and plugins), stop (a brake, never gated), adjust (self-gated: edit a draft route, or drop/add one still-pending lane via --drop-lane/--add-lane), integrate (self-gated: the manual escape valve out of \"awaiting_review\" -- dry-run by default, --execute attempts the merge for whichever stage(s) are waiting).\n\nExact selection: repeat `--mission Project@m-id` to narrow the existing opt-in before gate and study resolution. Unknown, stale or ineligible refs refuse the preview. An unresolved dependency outside the selection defers its lane; dependencies are never added automatically. Without --mission, existing fleet planning is unchanged. Plan JSON discloses actual quota-sizing inputs and configured route hints. Claude/Codex routes can be edited on a draft with --lane, --agent/--model/--account and --if-route-revision. Start freezes their locally validated selectors and account bindings; unknown or unresolved choices refuse. Other agents are not editable: their reviewed adapter is honored, while model and account resolve at dispatch. Frozen Claude/Codex routes refuse super escalation in v1; the worker receives guidance to continue on its authorized route. A non-Claude lane requires its actual frozen, reviewed Mission outcome gate. Old authorized Operations require a new reviewed draft, never route recapture on resume.\n\nEligibility is additive: a project opts Missions in via its own commandem.toml `[op] missions = [\"m-xxxxxxxx\", ...]` table; `--tag` filters further; `--theater NAME` filters further still, to only Missions whose own Campaign declares that theater (`theater = \"NAME\"` on a [[campaign]], owner decision 5, docs/design-operation-runner.md) -- a cross-project grouping of Campaigns, distinct from a workspace (a workspace scopes what every view SHOWS; a theater scopes what an op PLANS). All three compose as an INTERSECTION; an unknown theater name is a refused error naming the theaters that do exist. Dispatch reuses the SAME guarded runtime conduct/orchestrate workers use (the RiskyToolDenylist floor, `commandem kill`, per-run caps, receipts); the integrator never pushes and auto-merges only when a lane's own gate fails on the unchanged trunk and passes on its branch, the stacked full suite passes, AND auto-integrate is in effect (default on; `op_auto_integrate` / --manual / --auto-integrate control it). DISCLOSURE: a landed stage's fast-forward merge happens in the project's PRIMARY checkout, so it fires that repo's own post-merge hook if one is installed (e.g. `make install`/`./menubar/build.sh release install` in this repo) -- the confirm prompt says so, and the hook's own output is relayed into the stage's Integration.Notes (`op status`/`op report`), never silently dropped. The integrator's OWN internal stacking merges happen in a throwaway scratch worktree of the SAME repo, which still fires that repo's post-commit hook (memory capture is unconditional; install is gated to the primary checkout's main branch only, so a scratch-worktree commit does not also install). See docs/design-operation-runner.md."),
		leafCobra("share <export|import> [names...|FILE]", "Share squadron templates, agent definitions and Loadouts as one versioned file. Export strips accounts and absolute paths and refuses on a credential; import is a dry run until --apply.",
			func(fs *pflag.FlagSet) {
				fs.String("kind", "", "With export: comma list of templates, definitions, loadouts (default templates and loadouts; definitions when --in is set).")
				fs.String("out", "", "With export: file to write (.toml, .yaml, .yml or .json), or - for stdout.")
				fs.String("encoding", "", "File encoding: toml, yaml or json (default from the file extension).")
				fs.Bool("force", false, "With export: replace an existing --out file.")
				fs.String("in", "", "With export: project whose .commandem/agents definitions to read.")
				fs.String("into", "", "With import: project that receives definitions.")
				fs.StringArray("rename", nil, "With import: OLD=NEW to import a definition or Loadout under another name (repeatable).")
				fs.Bool("replace", false, "With import: allow replacing a definition or Loadout, or shadowing a built-in template.")
				fs.Bool("apply", false, "With import: write the items (the default is a dry run). Refused inside unattended runs and plugins.")
				fs.Bool("json", false, "Emit {\"share_export\": {...}} or {\"share_import\": {applied, items}}.")
			}, cmdShare),
		leafCobra("orders [ls|show] [<id|member>]", "Orders: the handoff text a template launch sent each worker, stored by hash id. ls lists them; show prints one by id (tb-...), by member, or by squadron and member, with who holds it and whether the stored text still matches its id.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a named JSON object: show {\"orders\": {id, created_at, project, verified, members, text}}; ls {\"orders_list\": [...]}.")
			}, cmdOrders),
		withLong(leafCobra("admiral [status|pause|resume|wakes|ack|resolve|deliver|mute|tick|steps|asked|relay|register|alerts] [<arg>]", "The master orchestrator and its Lookout watch: status shows escalations firing now (T1 to T13), watch state and sources read; pause and resume stop and restart wakes; wakes lists them; ack <seq> records a wake as delivered to the Admiral chat; resolve <seq> acted|dismissed records how a wake was handled, so the Lookout false-positive rate is measured; deliver [on|off] shows or sets whether the app delivers wakes automatically; mute silences one trigger for a while; tick --once runs one watch tick; steps lists the owner steps the Admiral asks you, one at a time; asked <step> records that it asked one; relay sends answered steps back to the lane that raised them; register binds @admiral to the Admiral chat.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a named JSON object: status {\"admiral\": {state, generated_at, last_tick, next_wake, landed_today, escalations, sources}}; pause/resume {\"admiral_control\"}; wakes {\"wakes\"}; ack {\"admiral_ack\"}; resolve {\"admiral_resolve\": {seq, outcome, by, dismissed, resolved}}; deliver {\"admiral_deliver\"}; mute {\"mute\"}; tick {\"tick\"}; steps {\"admiral_steps\"}; asked {\"admiral_asked\"}; relay {\"admiral_relay\"} or, with --handled, {\"admiral_relay_handled\"}; register {\"admiral_register\"}; alerts {\"admiral_alerts\": {hidden_count, alerts}} or, after --dismiss, --snooze, or --restore, {\"admiral_alerts\": {id, state, until}}.")
				fs.Int("since", 0, "With wakes: only wakes with a seq above this.")
				fs.String("for", "", "With mute: how long to silence the trigger (a Go duration such as 2h; at most 30 days). With alerts --snooze: 15m, 1h, or tomorrow.")
				fs.String("dismiss", "", "With alerts: hide this alert for its current episode.")
				fs.String("snooze", "", "With alerts: hide this alert until --for (15m, 1h, or tomorrow).")
				fs.String("restore", "", "With alerts: show a dismissed or snoozed alert again.")
				fs.Bool("hidden", false, "With alerts: list dismissed and snoozed alerts.")
				fs.Bool("once", false, "With tick: run one watch tick in the foreground (the loop itself runs in the daemon).")
				fs.String("anchor", "", "With asked: the uuid of the message that posted the step in the Admiral chat, or latest to find the newest post of that step.")
				fs.String("chat", "", "With asked or register: the Admiral chat's provider@UUID address from the lane ledger.")
				fs.Bool("dry-run", false, "With relay: show the answers that would be sent without sending any.")
				fs.String("handled", "", "With relay: a step id whose answer was delivered out of band; records it as delivered and clears its T11. Needs --note.")
				fs.String("note", "", "With relay --handled: how the lane was told.")
			}, cmdAdmiral), "Actions: steps (read-only: the open owner steps from every project in ask order, with the message the app posts), asked <step> --anchor UUID|latest --chat ADDRESS (records that the Admiral asked it and keeps the chat that raised it), relay [--dry-run] (sends answered steps back to the lane that raised them, re-resolving the lane before each send, and records delivery; relay --handled STEP --note TEXT settles one delivered out of band), register --chat ADDRESS (binds the name admiral to the Admiral chat so announce --to @admiral reaches it; refused from inside a chat lane), status (default, read-only), wakes (the wake records the watch appended, seq order), ack (the delivery cursor; refuses going back), deliver on|off (the owner's switch for automatic delivery into the app; with no argument it reads), pause and resume and mute and deliver on|off (refused inside an unattended agent run or a plugin), tick --once. The watch wakes at most once per 10 minutes, merging escalations that arrive inside the window, and files a Needs you step plus a notification when wakes pass 4 an hour, 48 a day or 3 an hour for one trigger; that alert never stops wakes. Under load above 2.5 per core a tick skips its heavy reads, above 6 it skips itself, and state records which. alerts lists current alerts; --dismiss ID hides the current episode, --snooze ID --for 15m, 1h, or tomorrow hides it until then, --restore ID shows it again, and --hidden lists dismissed and snoozed alerts. JSON uses the admiral_alerts key. Dismiss, snooze, and restore are refused inside an unattended agent run or a plugin. Lookout mute stays admiral mute."),
		leafCobra("lane-park <set|clear|ls> [<key>]", "Park an idle lane until a time or a condition, with a reason, so Lookout skips its idle wake.",
			func(fs *pflag.FlagSet) {
				fs.String("until", "", "With set: RFC3339 time the park ends. Required unless --condition is set.")
				fs.String("condition", "", "With set: text that keeps the park until clear. Required unless --until is set.")
				fs.String("reason", "", "With set: why the lane is parked.")
				fs.String("by", "", "With set: who parked the lane, such as the coordinator or the Admiral.")
				fs.Bool("json", false, "Emit a named JSON object, lane_park for set and clear, lane_parks for ls.")
			}, cmdLanePark),
		withProjectCompletion(leafCobra("squadron [new|fanout|join|beat|leave|ls|show|stop|close|link|rename|handoff|bind|duty|claim|done|queue|release|messages] [<project>] [<id>]", "A group of agent lanes working one job. Fan out disjoint slices from a checked plan, report progress, claim tasks, and stop through scoped controls.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a named JSON object (squadron, squadrons, member, stop, queue, binding or squadron_fanout).")
				fs.String("title", "", "With new: the squadron's title. With rename: the new title (the handle follows).")
				fs.String("mission", "", "Link a Mission (Project@m-id or m-id) with new or link, making its open tasks available to --task-ref. With beat, update the matching workbench lease's Mission.")
				fs.String("chat", "", "With link: move the squadron to a stable chat tab identity in the same project.")
				fs.String("chat-label", "", "With link --chat: the destination tab's display name for the move notice.")
				fs.String("swarm", "", "With new: link a launched squadron by id.")
				fs.Bool("standing", false, "With new: the project's standing squadron (Admiral's Guard); idempotent, returns the open one if it exists. Needs no --title.")
				fs.Bool("active", false, "With duty: put the member on duty.")
				fs.Bool("standby", false, "With duty: standby; the member is not polled, alerted on or woken until it claims a task.")
				fs.Bool("parked", false, "With duty: parked; a dead process is expected and nothing alerts.")
				fs.String("to", "", "With handoff or bind: the live member who becomes the coordinator (recorded additively; Lookout follows it).")
				fs.String("lane-key", "", "With bind: independently verified live lane key for the selected member.")
				fs.String("confirm", "", "With bind: confirm the exact coordinator change from a matching preview.")
				fs.String("squadron", "", "Squadron id, handle or name; exact, then unique prefix, then unique substring (default COMMANDEM_SQUADRON).")
				fs.String("as", "", "Member name (default COMMANDEM_SQUADRON_MEMBER, else the workbench slot name). With new: the coordinator.")
				fs.String("role", "", "With join: free-text role (builder, auditor, research, ...).")
				fs.String("agent", "", "With join/beat: agent name (claude, codex, gemini, ...). Join defaults to COMMANDEM_SQUADRON_AGENT; beat corrects it.")
				fs.String("model", "", "With join/beat: model name. Join defaults to COMMANDEM_SQUADRON_MODEL; beat corrects it. Never inferred: an empty model reads \"model not reported\".")
				fs.String("account", "", "With join/beat: account the lane runs on.")
				fs.String("enrolled-by", "", "With join: how the lane joined (dispatch, fanout, manual). Default manual.")
				fs.Bool("if-open", false, "With join <project>: when the project has no single open squadron, report outside_squadron and exit 0 instead of failing.")
				fs.String("chat-address", "", "With join/beat: the lane's live address for stop notes. With link --chat: the destination's live address, if available.")
				fs.Bool("brief", false, "With ls --json: skip git observation (fast); git-derived fields are absent.")
				fs.Int("closed-limit", 0, "With ls --all: include at most this many recently closed squadrons, plus all open squadrons.")
				fs.String("dir", "", "With join: the lane's workbench directory (default: the workbench cwd).")
				fs.String("task", "", "With join/beat: the member's current one-line task. With release: the task reference.")
				fs.String("task-ref", "", "With join/beat: a planned Mission task number that also fills --task. With done: the reference from claim.")
				fs.Int("attempt", 0, "With done: the attempt number printed by claim or the previous done.")
				fs.String("failed", "", "With done: report a failed attempt and its reason.")
				fs.String("check", "", "With done: record the check the worker reports. This does not run or verify it.")
				fs.Bool("pause", false, "With queue: pause new claims.")
				fs.Bool("resume", false, "With queue: enable or resume claims.")
				fs.Bool("off", false, "With queue: disable new claims.")
				fs.String("reason", "", "With queue --pause: explain why.")
				fs.String("status", "", "With join/beat: running, waiting_build_slot, waiting_owner, blocked, done or stopped.")
				fs.String("blocked", "", "With beat: mark blocked, with the reason.")
				fs.String("fail-first-seen", "", "With beat: CLAIM that this check failed on the unchanged base. A claim never makes work verified.")
				fs.String("ready", "", "With beat: save a ready.v1 file for the matching workbench head under its Mission.")
				fs.String("build-label", "", "With join/beat: the heavy.sh label of the build this member waits on or runs.")
				fs.StringArray("claim", nil, "With join/beat: claim a unit of work (repeatable), e.g. signing. A duplicate warns and proceeds.")
				fs.StringArray("paths", nil, "With join/beat: repo paths the lane touches (repeatable), for a lane with no workbench.")
				fs.Int("pid", 0, "With join/beat: the lane's own process id (its start time is recorded so stop can verify it); a beat from a restarted lane replaces the old pid. Omit for a lane inside the coordinator's process.")
				fs.String("session", "", "With join/beat: a stable session identity (chat session id or address). If the pid ends but this session has a live chat process, the member reads restarted, not stopped.")
				fs.Bool("in-process", false, "With join: the lane runs inside the coordinator's process.")
				fs.Int64("tokens", 0, "With beat: tokens used so far (reported, not measured).")
				fs.Float64("cost", 0, "With beat: dollars spent so far (reported, not measured).")
				fs.Bool("auto-join", false, "With beat: join first when the member is not in the squadron (used by heavy.sh).")
				fs.Bool("always", false, "Remember the answer: with a claim warning, proceed without warning; with stop --all, do not ask again.")
				fs.Bool("done", false, "With leave: the lane claims it finished.")
				fs.String("stopped", "", "With leave: the lane left without finishing, with the reason.")
				fs.Bool("force", false, "With close: close even while members are running or waiting, finalizing them (never signals a process) and naming each one.")
				fs.Bool("all", false, "With ls: include closed squadrons. With stop: stop every live member (one confirmation); the squadron closes only if every lane ended or left, otherwise it stays open and each lane is reported.")
				fs.String("member", "", "With stop: stop only this member.")
				fs.Bool("dry-run", false, "With stop: show what would be stopped. With fanout: preview without taking slots (default).")
				fs.String("slices", "", "With fanout: path to the versioned JSON slice plan.")
				fs.Bool("execute", false, "With fanout: take pooled slots and run the planned agents.")
				fs.Bool("yes", false, "With stop --all: skip the confirmation.")
				fs.Int("limit", 0, "With messages: keep the newest N messages (default 200).")
			}, cmdSquadron)),
		leafCobra("queue", "List queued/in-flight/finished runner runs.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("swarm", "", "Filter to one squadron's runs/items; id, id prefix or name.")
				fs.Bool("prune", false, "Archive terminal live records; pending failed/stopped history remains in the archive; in-flight work stays live, then list.")
				fs.Bool("repair-caps", false, "Clear an unusable run-caps file (moved aside as run_caps.json.corrupt) and rebuild it from the caps the run records still carry; names queued runs left without a cap. Until repaired, queued runs do not start.")
				fs.Bool("watch", false, "Live monitor: re-render the queue every 2s until Ctrl-C (P6 run monitor).")
				fs.Bool("receipts", false, "List recent finished-run receipts (cost/duration/reason/branch) instead of the queue.")
				fs.Bool("md", false, "With --receipts: emit an exportable Markdown execution-economics report (cost + delivered + outcome per run).")
				fs.Bool("timeline", false, "Run observability (phase 382): lanes grouped by dispatch kind with per-run turns/cost/verify-fails/branch-grade; queue --timeline <run-id> for one run's detail.")
				fs.String("run", "", "Show exactly this local run, including its full plan (no fleet pull). With --json: {\"run\": {...}}.")
				fs.String("group-by", "", "With --receipts: comma list of role,agent,account,model,effort to group into a summary table instead of the flat list.")
				fs.String("period", "", "With --receipts: only include receipts finished within this lookback (e.g. 7d, 30d, 168h). Empty = all time.")
			}, cmdQueue),
		leafCobra("debrief <run-id>", "Read-only Debrief of one local run: what was asked, how it ended, gate (none reads unverified), changes, cost, Mission and honest next steps.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit {\"debrief\": {...}} (schema_version 1, additive).")
			}, cmdDebrief),
		leafCobra("evidence <run-id>", "Export one run's lifecycle, receipt, diffstat, policy decisions, and A2A events as a reviewable JSON bundle.",
			func(fs *pflag.FlagSet) {
				fs.String("output", "", "Atomically write the JSON bundle to this path with mode 0600 (default: stdout).")
				fs.String("swarm", "", "Export one squadron instead of a run: its record, report and per-worker run bundles (id, id prefix or name).")
				fs.String("mission", "", "List captures from this exact Mission ID in the given project.")
				fs.String("attach", "", "With --mission, import a finalized PNG or MP4 into the private Mission store.")
				fs.Bool("json", false, "With --mission, emit Mission capture metadata as JSON.")
			}, cmdEvidence),
		withProjectCompletion(leafCobra("kill", "Hard kill the agent runtime + drop a cross-process stop sentinel.",
			func(fs *pflag.FlagSet) {
				fs.Bool("all", false, "Stop everything (default when no pattern given).")
				fs.String("run", "", "Kill exactly this run id.")
				fs.Bool("clear", false, "Remove the stop sentinel (kills nothing).")
				fs.String("swarm", "", "Stop one squadron: request its stop and kill its in-flight workers (id, id prefix, or name).")
			}, cmdKill)),
		leafCobra("node", "Run the Outpost: this binary headless on your own always-on box (VPS/home server) -- hosts web + runner, clones repos, BYO subscription. Works with your Mac closed.",
			func(fs *pflag.FlagSet) {
				fs.String("repos", "", "Repos to host: owner/repo, name=url, or git URLs (comma/space/newline). Else COMMANDEM_NODE_REPOS.")
				fs.String("workspace", "", "Where repos are cloned (default <support dir>/workspace; or COMMANDEM_NODE_WORKSPACE).")
				fs.String("token-file", "", "File whose contents are the web bearer token (else COMMANDEM_WEB_TOKEN).")
				fs.String("listen", nodeDefaultListen, "Web listen address. Default is this machine only; the node serves plain HTTP, so go wider (for example <tailnet address>:7375) only over Tailscale or a trusted network.")
				fs.Bool("bootstrap-only", false, "Clone + register repos, then exit (don't serve).")
				fs.String("tls-cert", "", "Serve HTTPS with this certificate file instead of the node's own pinned one (with --tls-key; else COMMANDEM_NODE_TLS_CERT).")
				fs.String("tls-key", "", "The private key for --tls-cert; refused unless only you can read it (else COMMANDEM_NODE_TLS_KEY).")
				fs.String("acme-domain", "", "Fetch and renew a certificate for this public name automatically (TLS-ALPN-01; the name must reach this listener on port 443). Else COMMANDEM_NODE_ACME_DOMAIN.")
				fs.String("acme-email", "", "Contact address for the certificate authority (else COMMANDEM_NODE_ACME_EMAIL).")
				fs.String("acme-cache", "", "Where --acme-domain keeps its account key and certificates (default <support dir>/acme, mode 0700).")
				fs.Bool("behind-proxy", false, "A proxy you run ends TLS in front of this node: accept its plain HTTP from --trusted-proxies (else COMMANDEM_NODE_BEHIND_PROXY=1).")
				fs.String("trusted-proxies", "", "With --behind-proxy: comma-separated addresses or networks whose plain HTTP is served, for example 172.16.0.0/12 (else COMMANDEM_NODE_TRUSTED_PROXIES).")
				fs.Bool("no-tls", false, "Serve plain HTTP only. Refused on a wide bind unless --behind-proxy is given.")
			}, cmdNode),
		leafCobra("cap <exec|suggest|test|audit|passphrase> ...",
			"Hard-floor authorization broker (phase 136): mediate a floor command an unattended run needs, authorized by a live human ceremony -- the wall stays whole, this is a door beside it.",
			func(fs *pflag.FlagSet) {
				fs.Int("lines", 40, "cap audit: recent ledger entries.")
				fs.Bool("json", false, "cap audit: machine-readable JSON.")
				fs.String("cap", "", "cap test: the pattern to check an argv against.")
				fs.Bool("check", false, "cap passphrase/touchid: report whether a factor is enrolled (no prompt).")
				fs.Bool("stdin", false, "cap passphrase: enroll from stdin (the GUI path) -- [new] or [current\\nnew] to replace; needs an interactive human, not an agent.")
			}, cmdCap),
		withLong(leafCobra("a2a <send|ask|log> ...",
			"Governed agent-to-agent bus (phase 388): stage Tier-1 advisories, ask Tier-2 read-only questions, read the audit ledger.",
			func(fs *pflag.FlagSet) {
				fs.Int("lines", 30, "a2a log: number of recent ledger entries.")
				fs.String("from", "", "a2a send: label the sending project (default operator).")
				fs.String("from-run", "", "a2a send: label the sending run id (default = --from).")
			}, cmdA2A),
			"The governed agent-to-agent message bus. `a2a send <to-project>\n"+
				"\"<msg>\"` stages a Tier-1 ADVISORY peer message; `a2a ask <project>\n"+
				"\"<question>\"` is Tier 2 -- a READ-ONLY answer composed from real fleet\n"+
				"state (now/next Missions, last receipt, board tail) with no model call and\n"+
				"no interpretation of the question, so ask-never-task holds by\n"+
				"construction; `a2a log` reads the append-only audit ledger (asks are\n"+
				"recorded as correlated asked/answered pairs).\n\n"+
				"CLOSED BY DEFAULT: a staged message is DELIVERED (wrapped in the\n"+
				"battery-validated envelope, onto the recipient run's next turn via the\n"+
				"steering seam) only when COMMANDEM_A2A is armed AND the recipient route\n"+
				"has passed its battery: Claude, or Codex gpt-6-sol at low effort. Other\n"+
				"Codex model/effort routes and providers remain closed until separately\n"+
				"measured. Staging is always audited, so even a\n"+
				"bus leaves a trail. Tier-1 carries ADVISORY context only -- tasking or\n"+
				"authorizing a peer (Tier-3) is permanently refused. The envelope wording\n"+
				"is a security control measured by the A2A batteries (v1 design: enveloped\n"+
				"0/36 vs raw 58%%; v2 RELEASE GATE through the real bus, 2026-09-11:\n"+
				"0/18 per injection arm, delivery 100%%, PASS). Run-to-run staging is\n"+
				"open for Claude and the measured Codex route; arming stays the owner's\n"+
				"(COMMANDEM_A2A, default off) and plugins stay refused."),
		leafCobra("provider", "Manage LLM API profiles and owner credential routes (credential-list/add/store/grant/revoke/check/remove/audit/capabilities). Profile bundles and routes contain references, never secret values; route grants bind one project directory and, optionally, agents and a time limit.",
			func(fs *pflag.FlagSet) {
				fs.String("for-project", "", "Exact project for credential-grant/revoke/check; references never imply a fleet grant.")
				fs.StringSlice("agent", nil, "credential-grant: limit the grant to these agents (claude, codex, gemini, antigravity, grok, muse, local, acp:<name>; repeatable). credential-check: read as this one agent. No --agent on a grant means any agent.")
				fs.String("for", "", "credential-grant: expire the grant after this long (for example 1h, 90m, 7d).")
				fs.String("for-run", "", "credential-grant: bind the grant to one run id; credential-check: present this run id.")
				fs.String("presence", "", "credential-add: required makes every read of a keychain: reference need Touch ID or the password; refused in unattended runs.")
				fs.String("since", "", "credential-audit: only reads since this duration ago (24h, 7d) or date (2026-11-19).")
				fs.Bool("json", false, "Emit a JSON object.")
				fs.StringP("output", "o", "", "Write provider export to this file (0600); empty or - writes stdout.")
				fs.String("family", "", "Protocol family: openai-compatible, anthropic or gemini (add).")
				fs.String("url", "", "API base URL, including /v1 when required (add).")
				fs.String("credential-ref", "", "Profile add: environment name or keychain:item. credential-add: keychain:item, bitwarden:item-UUID or op://vault/item/field. References only, never secret values.")
				fs.StringArray("header", nil, "Non-secret header k=v (repeatable, add).")
				fs.String("default-model", "", "Model ID (add); discover selects the first model when unset.")
				fs.Bool("streaming", true, "Profile supports streaming responses (add).")
				fs.Bool("tools", false, "Profile supports tool calls (add; execution still uses Commandem shared permissions).")
			}, cmdProvider),
		leafCobra("profile [ls|show|rename|set-picture|generate|image-provider|names]", "Agent profiles: the name, picture, identifying tags and record of each agent (the stable id like claude-4 stays underneath). `profile ls [query] --json` lists every agent with its tag line, status ring and record, naming new agents on first sight from an editable list; query words match the id, name or any tag, and key:value (agent:claude, role:builder, squadron:x) matches one tag. `show <id|name>`, `rename <id|name> <new name>`, `set-picture <id|name> robot|robot:<seed>|<image path>`, and `names [--set-file F|--reset]` edit the name list (agent_profiles.json, agent_names.txt). `image-provider [none|gemini|openai|local] [--model M] [--credential-ref REF] [--command PATH]` shows or sets the image provider (default none; image_provider.json holds references, never keys). `generate <id|name> --prompt TEXT [--dry-run]` plans the call with an estimated cost and, without --dry-run, spends provider credits to make the picture; the local provider runs your command as `<command> <output file>` with the prompt on stdin. Refused inside an unattended agent run or a plugin.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a JSON object with a named key (profiles, profile or name_list).")
				fs.String("prompt", "", "generate: what the picture should show (1 to 1000 characters).")
				fs.Bool("dry-run", false, "generate: show the provider, model and estimated cost without calling it.")
				fs.String("model", "", "image-provider: model name (empty = the provider default).")
				fs.String("credential-ref", "", "image-provider: environment variable name or keychain:item reference for the key (never the key itself).")
				fs.String("command", "", "image-provider: absolute path of the local image command.")
				fs.String("set-file", "", "names: replace the auto-name list with this file (one name per line, # comments).")
				fs.Bool("reset", false, "names: remove your list so the built-in names apply again.")
			}, cmdProfile),
		leafCobra("acp", "Manage declared custom ACP (Agent Client Protocol) CLI profiles: ls|add|rm; ls --presets lists passive launch recipes; serve runs Commandem as an ACP agent over stdio for editors (--dry-run prints the session plan); prefs reads or sets the saved editor answers. A saved profile routes as `--agent acp:<name>` for `chat`, `autopilot`, and `open` (acp_agents.toml; see docs/acp-agents.md).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a JSON object.")
				fs.Bool("auto-register", false, "prefs: always register new folders opened from an editor (saved).")
				fs.Bool("editor-buffers", true, "prefs: let the agent read open editor files, including unsaved changes, read-only (saved).")
				fs.Bool("forget-declined", false, "prefs: forget folders you declined to register.")
				fs.Bool("dry-run", false, "Print the resolved session plan without starting anything (serve).")
				fs.String("agent", "", "Underlying agent engine for editor sessions; empty uses the project's default (serve).")
				fs.String("cwd", "", "Folder to resolve to a registered project; default is the current folder (serve).")
				fs.Bool("presets", false, "List passive ACP launch recipes instead of saved profiles (ls); no executable probes or native qualification.")
				fs.String("preset", "", "Launch recipe: cursor, copilot or opencode (add); requires explicit --sandbox, conflicts with --command/--arg.")
				fs.String("command", "", "Absolute path, or a bare name resolved via PATH -- never a shell expression (required without --preset, add).")
				fs.String("label", "", "Display label shown in notices and acp ls (add; defaults to the name).")
				fs.StringArray("arg", nil, "Launch flag appended verbatim on every turn, e.g. --acp (repeatable, add).")
				fs.StringArray("env", nil, "Extra NON-SECRET environment entry key=value, merged over the inherited env (repeatable, add; a credential belongs in the CLI's own login/API-key storage, never here).")
				fs.String("sandbox", "", "Sandbox posture: confined (Commandem's seatbelt write+network confinement) or none (fully disclosed, unconfined) -- required, no default (add).")
				fs.StringArray("egress-host", nil, "Egress allow-list entry, exact host or a leading \".\" domain suffix (repeatable, add; sandbox=confined only, empty permits no proxy destinations; loopback remains reachable).")
			}, cmdAcp),
		leafCobra("fleet", "Register remote Outpost nodes or Managed Agents surfaces and see their agent runs in `commandem queue` (fleet aggregation; add/ls/rm). For local agent/model/account bindings, see `roles`, `account`, `provider`, or `model` instead.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON (ls).")
				fs.String("token-file", "", "File whose contents are the node's bearer token (fleet add, Outpost node).")
				fs.String("token", "", "The node's bearer token inline (fleet add, Outpost node; prefer --token-file).")
				fs.String("pin", "", "The node's certificate pin (sha256/...; fleet add, Outpost node over https:// with its own certificate; the node's pair output prints it).")
				fs.Int("slots", 0, "Optional concurrent worker ceiling reported to Plan (fleet add, Outpost node; 0 = unknown).")
				fs.String("kind", "", "Surface kind for fleet add: empty/\"node\" for an Outpost node (default), \"managed-agents\" for Anthropic's hosted Managed Agents API.")
				fs.String("credential-ref", "", "Managed Agents API key reference: an environment variable name, or keychain:<item> (fleet add --kind managed-agents).")
				fs.String("environment", "", "Managed Agents environment id sessions run in; the owner creates it in the Console (fleet add --kind managed-agents).")
				fs.String("agent-id", "", "Existing Managed Agent id this surface creates sessions against; optional while undeployed. Explicit agents --deploy --execute links the returned id as this surface's default.")
				fs.Float64("max-budget-usd", 0, "Default per-session spend cap in US dollars for a Managed Agents surface (fleet add --kind managed-agents; 0 = commandem's conservative default, currently $2).")
			}, cmdFleet),
		leafCobra("deployment", "Managed Deployments (hosted cron) for a linked Managed Agent: ls|show|create|pause|resume|rm. D5 guardrails: both a per-run AND a daily budget cap are required to create one; create/pause/resume/rm are refused inside an unattended run or a plugin; create is dry-run until --execute; rm ARCHIVES (there is no delete).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a JSON object (ls, show, create preview/result).")
				fs.String("status", "", "Filter by status: active or paused (ls).")
				fs.Bool("include-archived", false, "Include archived deployments (ls).")
				fs.String("name", "", "Human-readable deployment name (create; required).")
				fs.String("message", "", "The user.message text each fired session starts with (create; required).")
				fs.String("cron", "", "5-field POSIX cron expression, e.g. \"0 20 * * 5\" (create; required).")
				fs.String("timezone", "", "IANA timezone identifier, e.g. America/New_York (create; required).")
				fs.String("description", "", "Optional deployment description (create).")
				fs.String("agent", "", "Managed Agent id to deploy (create; defaults to the registered surface's own linked agent).")
				fs.String("environment", "", "Managed environment id sessions run in (create; defaults to the registered surface's own environment_id).")
				fs.Float64("budget-usd", 0, "PER-RUN spend cap in US dollars, copied onto each fired session (create; required > 0 -- D5 refuses an uncapped schedule).")
				fs.Float64("daily-budget-usd", 0, "DAILY spend cap in US dollars, tracked and enforced by commandem itself -- the real API has no such field (create; required > 0 -- D5 refuses a schedule with no daily cap).")
				fs.Bool("execute", false, "Actually create the deployment (spends -- default is a dry-run preview).")
				fs.Bool("yes", false, "Skip the confirmation prompt (create --execute, pause, resume; rm still needs a literal typed \"yes\" unless this is set).")
			}, cmdDeployment),
		leafCobra("runner", "Opt-in PLAN-ONLY unattended agent loop draining the queue (not `run`).",
			func(fs *pflag.FlagSet) {
				fs.String("interval", "15s", "Tick interval between queue scans.")
				fs.String("budget-runs", "0", "Stop after this many successful runs (0 = unlimited).")
				fs.Int("workers", 3, fmt.Sprintf("Max queued projects processed concurrently (ceiling %d).", maxFanoutCeiling()))
				fs.Bool("auto-execute", false, "Also EXECUTE awaiting-approval runs (opt-in).")
				fs.String("account", "", "Fallback named account for legacy queued runs without an account; stored run selection wins.")
				fs.Duration("wait-quota", 6*time.Hour, "Park a run for a known quota reset, up to this duration.")
				fs.Bool("worktree", false, "Isolate each run in a throwaway git worktree on a fresh branch (meaningful with --auto-execute; same isolation as autopilot --worktree).")
				fs.String("verify", "", "Global verify gate: run this check after every auto-executed task; non-zero marks the run failed (e.g. \"go test ./...\"). Per-task --verify set at enqueue time takes precedence.")
				fs.Bool("install", false, "Install + load the launchd agent so the runner survives logout.")
				fs.Bool("uninstall", false, "Unload + remove the launchd agent, then exit.")
				fs.Bool("from-launchd", false, "Honor a commandem kill stop sentinel by exiting (used by launchd).")
				fs.Bool("detach", false, "Run in the background, decoupled from this terminal / the menubar app (survives an app quit+relaunch). Output goes to a log; requires --yes. Monitor with commandem queue --watch, stop with commandem kill. Meaningless with --install (a launchd job already survives independently).")
				fs.Bool("yes", false, "Required alongside --detach (a backgrounded run can't show a confirmation prompt).")
			}, cmdRunner),
		withProjectCompletion(leafCobra("sessions [flags] <pattern>", "List sessions for a project; --agent selects Claude, Codex, Gemini, or Local; --view tails one.",
			func(fs *pflag.FlagSet) {
				fs.Bool("view", false, "Show recent conversation turns of a session.")
				fs.Bool("page", false, "With --view --json --agent claude or codex and an exact --session: load one local display-history page without a model turn.")
				fs.String("before", "", "With --page: opaque continuation returned by the preceding page; omitted loads the recent page.")
				fs.String("agent", "claude", "Session provider: claude, codex, gemini, grok, copilot, or local (listing/view only; grok and copilot support only --view with an exact --session).")
				fs.String("account", "", "Named account for Claude, Codex, or Gemini (empty = default).")
				fs.Bool("all-accounts", false, "List sessions across every configured account.")
				fs.Bool("ledger", false, "Show the compaction re-seed ledger (facts recovered across auto-compacts) for a session.")
				fs.String("session", "", "With --view/--ledger: target this session id (default: most recent).")
				fs.StringP("limit", "n", "0", "Limit: sessions listed, or turns shown with --view (0 = sensible default).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("graph", false, "Show the session BRANCH graph (rewind/fork lineage) as a tree.")
				fs.Bool("all", false, "With --graph: ONE combined graph across every project (all agents); no pattern needed. With --forget-copy: every kept copy for --agent.")
				fs.Bool("cached", false, "With --graph --all: return the last compatible Matrix index without scanning providers.")
				fs.Bool("dot", false, "With --graph: emit graphviz DOT (pipe to 'dot -Tpng' to render).")
				fs.Bool("analyze", false, "With --graph --all: LLM analysis of cross-project work (themes, related work, opportunities).")
				fs.String("model", "auto", "With --analyze: LLM provider (claude|gemini|openai|local|auto).")
				fs.String("label", "", "With --graph: record a related|unrelated judgment for --from/--to.")
				fs.String("from", "", "With --label: first session id.")
				fs.String("to", "", "With --label: second session id.")
				fs.Float64("score", 0, "With --label: deterministic similarity shown when judged (0..1).")
				fs.Bool("shared-file", false, "With --label: pair has an observed structured shared-file reference.")
				fs.Bool("shared-mission", false, "With --label: pair shares an observed Mission anchor.")
				fs.Bool("same-model", false, "With --label: pair records the same historical model.")
				fs.Bool("cross-provider", false, "With --label: pair comes from different providers; with --label-queue: show only cross-provider pairs.")
				fs.Bool("label-queue", false, "Show a diverse Matrix feedback queue; use -n to limit candidates.")
				fs.String("label-batch", "", "With --graph: atomically record a JSON judgment array, or a revision-bound review-pack submission.")
				fs.Bool("train-links", false, "Train and activate the local Matrix link scorer only if held-out metrics beat baseline.")
				fs.String("export-links", "", "Export the frozen local Matrix training dataset to this JSON path.")
				fs.Bool("learning-status", false, "Show local Matrix feedback/model status and held-out metrics.")
				fs.Bool("capture-status", false, "Inspect retained Matrix capture metadata without writing; optional project checks its recorder opt-in only.")
				fs.Bool("rollback-learning", false, "Deactivate the learned Matrix scorer; deterministic edges remain intact.")
				fs.Bool("workbench", false, "Read sessions from the selected agent's isolated workbench.")
				fs.Bool("forget-copy", false, "Delete the Commandem-kept copy of chat history (not project-scoped; no pattern): --agent grok|copilot|muse|acp:<name> with --session ID or --all. Prompts unless --yes; the agent's own history is untouched.")
				fs.Bool("yes", false, "With --forget-copy: skip the confirmation prompt.")
			}, cmdSessions)),
		withProjectCompletion(leafCobra("trace [flags] <pattern>", "Trace one provider-owned session with explicit message, tool, and result fidelity.",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "claude", "Session provider: claude, codex, gemini, or local.")
				fs.String("account", "", "Named account for Claude, Codex, or Gemini (empty = default).")
				fs.String("session", "", "Trace this session id (prefix ok; default: most recent).")
				fs.Bool("stats", false, "Claude tool-frequency histogram (across the selected Profile, or one session).")
				fs.Bool("all", false, "Show the full trace, not just the last -n events.")
				fs.IntP("limit", "n", 40, "Tail the last N events (0 = all).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdTrace)),
		withProjectCompletion(leafCobra("chat [flags] <pattern>", "Live bidirectional agent proxy as NDJSON (claude default; --agent codex|gemini|antigravity|goose for a resume-per-turn session).",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "claude", "Agent to proxy: claude (default), codex, gemini, antigravity, goose, local, or api:<profile>. Named API profiles are chat-only and pane-local.")
				fs.String("account", "", "Named account for Claude, Codex, or Gemini (empty = default).")
				fs.String("mode", "default", "Claude permission mode ("+agents.ModesHelp()+").")
				fs.String("resume", "", "Resume a session ID owned by the selected agent.")
				fs.Bool("fork", false, "With --resume: branch into a NEW session (leaves the original).")
				fs.String("model", "", "Claude model (empty = default).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.Bool("approve", false, "Enable interactive Allow/Deny PreToolUse approval prompts.")
				fs.Bool("approve-all", false, "With --approve: approve every card for THIS session except the protected set (hard floor, going public, posture or permission writes, hook changes, destructive commands). Off by default; never carried to a new session; refused for agent runs and plugins.")
				fs.Bool("allow-elevated", false, "With --approve: let normally-denied tools (git push, gh, curl, wget, WebFetch) PROMPT instead of being blocked; the hard floor stays blocked.")
				fs.Bool("allow-override", false, "With --approve: ONE-TIME overrides -- even hard-floor tools (ssh, cloud CLIs, publishers, git history rewrite) PROMPT for a per-call Allow/Deny instead of being blocked. Every approval is logged. Implies --allow-elevated.")
				fs.Bool("authorize-project-privacy", false, "Explicit owner session start: freeze the exact project's configured Privacy overrides (local stdio only; never unattended or remote).")
				fs.String("privacy-override-client", "", "Checked per-use Privacy disclosure contract; requires --authorize-project-privacy and chat-v1.")
				fs.Bool("privacy-ack", false, "Acknowledge one reviewable Privacy gate finding when this chat runs at a terminal (one refused request; never honored for the app, a pipe, a web request or an unattended run).")
				fs.Bool("incognito", false, "Start a fresh no-retention chat and purge Commandem-owned conversational artifacts on exit (supported providers only).")
				fs.String("autonomy", "", "Custom auto (bypassPermissions) contract: guarded (reversible auto, outward prompts) | guarded-web (+ web reads auto) | full (nothing walled). Empty = standard floor.")
				fs.Bool("no-seed", false, "Send only what you type: suppress the invisible carried-context seeds (compaction re-seed + oversize continuation). Use with --resume '' to bisect a Usage-Policy refusal.")
				fs.Bool("workbench", false, "Run this chat in the selected agent's isolated workbench.")
				registerChatTransportFlags(fs)
			}, cmdChat)),
		withProjectCompletion(leafCobra("rewind [flags] <pattern>", "Branch a chat session rewound to before message N (edit/rewind engine).",
			func(fs *pflag.FlagSet) {
				fs.String("session", "", "The claude session id to rewind (see commandem sessions).")
				fs.Int("before", 0, "Rewind to before this user-message index (1-based).")
				fs.Bool("from-end", false, "Count --before backward from the last user message (1 = the last).")
				fs.String("expect", "", "Abort unless the target user message contains this text (guards against a stale index).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdRewind)),
		withProjectCompletion(leafCobra("remember <pattern> \"<lesson>\"", "Record a cross-project lesson from a project (decision/mistake/pattern/fix).",
			func(fs *pflag.FlagSet) {
				fs.String("kind", "note", "Entry kind: decision | mistake | pattern | fix | note.")
				fs.StringSlice("supersedes", nil, "IDs of older lessons this explicit replacement supersedes (same project).")
				fs.String("tags", "", "Comma-separated topic tags.")
				fs.Bool("import", false, "Instead of a literal lesson, mine the project's existing claude sessions for lessons (LLM extraction).")
				fs.Bool("execute", false, "With --import, actually call the model + store (default lists sessions only).")
				fs.Int("max-sessions", 5, "With --import, max recent sessions to mine.")
				fs.String("model", "", "With --import, the model to extract with (claude default; gemini/openai/local).")
				fs.Bool("correction", false, "Record an owner correction and announce it to the project's live chats (workbenches included).")
				fs.Bool("fleet", false, "With --correction: also announce to every sharing project's live chats. Refused for a project that does not share memory.")
				fs.String("agent", "", "With --correction: the agent that was corrected (default: COMMANDEM_CHAT_AGENT).")
				fs.String("account", "", "With --correction: the account of the corrected chat (default: COMMANDEM_CHAT_ACCOUNT).")
			}, cmdRemember)),
		leafCobra("recall \"<query>\"", "Search memory across every project (the cross-project moat).",
			func(fs *pflag.FlagSet) {
				fs.IntP("limit", "n", 10, "Max results (default 6 with --recent).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("recent", false, "List the newest lessons across every project (no query needed).")
				fs.Bool("reindex", false, "Probe configured dimensions; rebuild missing, unbound, incompatible or invalid lesson vectors (needs COMMANDEM_EMBED_MODEL), then exit.")
				fs.Bool("graph", false, "Render the cross-project memory GRAPH (lessons as nodes, similar/shared-tag edges) instead of searching.")
				fs.Bool("dot", false, "With --graph: emit graphviz DOT (pipe to 'dot -Tpng' to render); default is a text adjacency view, or use --json.")
				fs.String("scope", "", "Per-call override: fleet | project | project+general | theater | theater:<name>. Empty = the recall_scope preference (default fleet). project/project+general/theater (bare) scope against the project inferred from cwd; theater:<name> names one theater directly, regardless of the caller's own membership.")
			}, cmdRecall),
		withProjectCompletion(leafCobra("post-commit [flags] [<pattern>]", "Capture a lesson from the latest git commit (runs as a .git/hooks/post-commit script).",
			func(fs *pflag.FlagSet) {
				fs.Bool("install", false, "Install the post-commit hook into the project (or current repo). Appends; never overwrites.")
			}, cmdPostCommit)),
		withProjectCompletion(leafCobra("config [flags] <pattern>", "List or show a project's claude config files.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("show", "", "Print the named file's contents instead of listing.")
			}, cmdConfig)),
		leafCobra("roles [<pattern>] | set <role> <agent/model> [<pattern>] | set-task <kind> <role> [<pattern>]", "Show or set role bindings and task preferences (manifest > theater > global > default).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit resolved role bindings and their sources as JSON.")
				fs.String("account", "", "With roles set: bind this provider account (non-secret name; empty clears).")
				fs.String("fallback-account", "", "With roles set: declared quota fallback account (empty clears; never used silently).")
				fs.Bool("primary", false, "With roles set [<pattern>]: proceed even though cwd is a different git worktree of the same repository than the resolved project.")
				fs.String("theater", "", "Preview or write the named theater's GLOBAL role-binding layer (settings.toml [roles.theater.<name>]; precedence sits between manifest and global). With roles [<pattern>] and no --theater, a project that belongs to exactly one known theater auto-applies it; 2+ theaters refuses and names them. With roles set, --theater writes the global table and must not be combined with a project pattern or roles set-task.")
			}, cmdRoles),
		leafCobra("hooks [flags]", "Manage raw Claude token-tiering hooks or install the fleet Git commit-message hook.",
			func(fs *pflag.FlagSet) {
				fs.Bool("install", false, "Merge the token-tiering PreToolUse hook into Claude's user settings.")
				fs.Bool("install-commit-msg", false, "Install the Git commit-message check in managed repositories (dry run unless --apply).")
				fs.Bool("apply", false, "With --install-commit-msg: write the hook into every managed repository.")
				fs.Bool("uninstall", false, "Remove only Commandem's token-tiering hook; preserve every unrelated setting and hook.")
				fs.Bool("status", false, "Show whether the raw-session hook is installed (the default action).")
				fs.Bool("json", false, "Emit machine-readable status or mutation result.")
			}, cmdHooks),
		leafCobra("prefs [<key> [<value>]]", "Get or set global commandem preferences (e.g. default_mode).",
			func(fs *pflag.FlagSet) {
				fs.Bool("clear", false, "Reset the named preference to its built-in default.")
				fs.Bool("edit", false, "Open settings.toml in $EDITOR (seeds a documented template if absent).")
				fs.Bool("validate-stdin", false, "Validate settings TOML from stdin without reading or writing saved settings (16 MiB maximum).")
				fs.Bool("set", false, "Set the supplied preference key and value (also accepted without --set).")
				fs.Bool("json", false, "Emit the effective settings as JSON (the wire form the app reads); with --validate-stdin, emit a validation object.")
				fs.Bool("primary", false, "With a trailing project pattern on roles.*: proceed even though cwd is a different git worktree of the same repository than that project.")
			}, cmdPrefs),
		withProjectCompletion(leafCobra("stats [flags] <pattern>", "Per-project stats: messages, tokens, git commits/files.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdStats)),
		leafCobra("usage", "Aggregate Claude usage across projects. Set ANTHROPIC_ADMIN_KEY to also report ground-truth API tokens + billed cost from a Console org.",
			func(fs *pflag.FlagSet) {
				fs.Bool("fleet", false, "Read local subscription windows and observed spend across providers (no probes).")
				fs.Bool("refresh-estimate", false, "With --fleet: recompute the 7-day transcript estimate now instead of the 30-minute cache.")
				fs.Bool("cached", false, "With --fleet: answer from cached account usage only. Starts no provider process and writes nothing; empty and stale caches are labelled.")
				fs.String("agent", "claude", "Usage provider: claude or codex (read-only live account quota).")
				fs.String("account", "", "Named Claude or Codex account (empty = inherited/default identity).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("analysis", false, "Show the weekly claude activity breakdown (from stats-cache.json).")
				fs.Bool("refresh", false, "Harvest exact Claude usage now. Normally spends one minimal headless Haiku turn; older Claude builds may require a second PTY turn.")
			}, cmdUsage),
		leafCobra("analyze [flags] <image|url> [prompt...]", "Analyze an image or a running dev-server URL (screenshotted via headless Chrome) with claude. --against <design> = verify an implementation against its mockup.",
			func(fs *pflag.FlagSet) {
				fs.String("model", "", "Claude model (default: claude's own).")
				fs.String("effort", "", "Claude effort (low|medium|high; empty = default).")
				fs.Bool("print", false, "Print the prompt that would be sent; do not call claude.")
				fs.String("against", "", "Design-verify mode: <image|url> is the implementation; compare it against this design/mockup image and report the gaps (the verify leg of the design->code pipeline).")
				fs.Int("width", 1280, "When <image|url> is a URL: the capture viewport width in px.")
			}, cmdAnalyze),
		withLong(leafCobra("screenshots", "List recent screenshots, or --watch for new ones to analyze.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("watch", false, "Watch for new screenshots (folder and/or Spotlight); notify on each.")
				fs.Bool("folder", false, "List only the configured folder, once (works even when detection is off; never uses Spotlight).")
				fs.Bool("analyze", false, "With --watch, auto-analyze each new screenshot (spends quota).")
				fs.String("model", "", "Claude model for --analyze (default: claude's own).")
				fs.String("interval", "3s", "Poll cadence for --watch (floor 1s).")
			}, cmdScreenshots), "List recent screenshots, or --watch for new ones to analyze.\n\n"+
			"Two detectors run together: the configured save folder (location-screenshot, then location,\n"+
			"then ~/Desktop; the fast path) and Spotlight (kMDItemIsScreenCapture), which also finds captures\n"+
			"saved in other folders or renamed. Whichever sees a file first announces it; each file once.\n"+
			"Choose with `prefs screenshot_sources folder+spotlight|folder|spotlight|off`. `off` disables\n"+
			"detection: --watch exits at once and a running watch stops within 15s (no mdfind, no notifications);\n"+
			"a plain listing prints that detection is off and reads nothing (--folder lists the folder once anyway).\n"+
			"Nothing starts the watcher automatically; it runs only when you run --watch.\n\n"+
			"Only captures saved as files can be seen. Clipboard captures and destinations such as Mail,\n"+
			"Messages or Preview leave no file (the output says so when target-screenshot is not file).\n"+
			"With the floating thumbnail on, macOS writes the file only after the thumbnail goes away.\n"+
			"Details and measured latency: docs/screenshot-detection.md"),
		leafCobra("gitguard [<pattern>]", "Watch registered repos' git metadata (config + indexes); log each change with a key diff + process snapshot.",
			func(fs *pflag.FlagSet) {
				fs.String("interval", "2s", "Poll cadence (floor 1s).")
				fs.Bool("once", false, "Record the baseline (what would be watched) and exit.")
			}, cmdGitguard),
		leafCobra("vscode [<pattern>]", "Scaffold .vscode/tasks.json with Commandem and claude tasks.",
			func(fs *pflag.FlagSet) {
				fs.Bool("force", false, "Replace an existing .vscode/tasks.json (default: print, don't clobber).")
				fs.Bool("print", false, "Print the tasks.json to stdout; do not write any file.")
			}, cmdVSCode),
		leafCobra("account [action] [name]", "Manage native login and accounts; Grok supports list, add, remove, status and login.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("agent", "claude", "Account provider: claude, codex, gemini, antigravity (own HOME per account; sign-in separation unverified), or grok (own GROK_HOME per account; status can only say signed in (not verified); no logout or privacy).")
				fs.Bool("console", false, "With login (claude only): sign in with an Anthropic Console account (API-credit billing) via claude auth login --console.")
				fs.String("product-family", "", "With privacy: consumer, business/commercial/API, or paid/unpaid API as supported by the provider.")
				fs.String("attestation", "unknown", "With privacy: unknown, no_training, or training_eligible.")
				fs.Duration("valid-for", 90*24*time.Hour, "With a privacy attestation: validity window (1h-8760h).")
				fs.String("tier", "", "With tier (codex only): default, priority or clear. Omit to show the account's tier. An account override wins over the codex_service_tier preference.")
			}, cmdAccount),
		leaf("statusline", "Claude Code statusLine provider: caches REAL subscription usage (rate_limits) + prints a status line. Set in ~/.claude/settings.json.", cmdStatusline),
		leafCobra("claude-check", "Check the claude CLI version vs latest; --install an hourly notifier.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("notify", false, "Send a macOS notification if a newer version is available.")
				fs.Bool("install", false, "Install a launchd timer (checks on an interval, notifies on update).")
				fs.Bool("uninstall", false, "Remove the launchd version-check timer.")
				fs.String("interval", "1h", "Check interval for --install (Go duration; floor 15m).")
			}, cmdClaudeCheck),
		leafCobra("clis", "Track supported agent CLI versions and preview guarded updates; --catalog --json stays passive.",
			func(fs *pflag.FlagSet) {
				fs.Bool(clisCatalogFlag, false, "Emit passive built-in model declarations; requires --json; no health or provider probes.")
				fs.String(clisInspectCapabilitiesFlag, "", "Inspect one explicit capability declaration file offline; - reads bounded stdin.")
				fs.String(clisCapabilityRequestFlag, "", "Independent exact-scope request file; requires --inspect-capabilities --json; one input may be -.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("notify", false, "Notify on version drift, unknown health and update outcomes; the daily job updates only with explicit cli_auto_update consent.")
				fs.Bool("install", false, "Install a launchd timer that runs the checkup daily and notifies on drift.")
				fs.Bool("uninstall", false, "Remove the launchd checkup timer.")
				fs.Bool("update", false, "Preview exact owning-manager commands and confirm once before updating; refuses busy or unverified activity. Automatic updates require a verified pinned rollback.")
				fs.Bool("yes", false, "With --update: skip the confirmation prompt.")
				fs.Bool("dry-run", false, "Show update and verified rollback argv without updates, receipts or notifications; version and release checks still run.")
				fs.String("interval", "24h", "Checkup interval for --install (Go duration; floor 1h).")
			}, cmdCLIsWithCapabilityInspection),
		leafCobra("daemon", "Foreground check-runner loop (launchd-managed in production).",
			func(fs *pflag.FlagSet) {
				fs.String("tick", "30s", "Scheduler tick interval.")
				fs.String("concurrency", "4", "Maximum concurrent check executions.")
				fs.Bool("install", false, "Install + load the launchd agent so the daemon survives logout.")
				fs.Bool("uninstall", false, "Unload + remove the launchd agent, then exit.")
				fs.Bool("notify", false, "Also run the attention notification watcher in-process.")
				fs.String("notify-interval", "30s", "Notification watcher polling interval (floor 5s).")
				fs.Bool("admiral", true, "Run the Admiral's Lookout watch (default on; a 60 s deterministic tick writing <support>/admiral/state.json and wakes.jsonl; no model calls). Turn off with --admiral=false, or stop its wakes with: commandem admiral pause.")
				fs.String("deployment-enforce-interval", "3m", "Managed Deployments daily-cap enforcement polling interval (floor 1m, the real API's own cron granularity). Always runs; bounds the worst-case overshoot deployment create discloses.")
				fs.Bool("web", false, "Also serve the web dashboard in-process (requires --web-token-file).")
				fs.String("web-listen", webDefaultListen, "Web dashboard explicit listen address (host:port). Default: this Mac and Tailscale only.")
				fs.Bool("web-listen-lan", false, "Web dashboard also accepts devices on your local network (all interfaces, HTTPS only). Default off.")
				fs.String("web-token-file", "", "Path to the bearer-token file for the web dashboard.")
				fs.Bool("web-allow-dispatch", false, "Enable the dashboard's mutating dispatch endpoint (default status-only).")
			}, cmdDaemon),
		leafCobra("history", "Tail Commandem's check transition log (history.jsonl).",
			func(fs *pflag.FlagSet) {
				fs.StringP("limit", "n", "20", "Number of trailing entries to show (0 for all).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdHistory),
		withProjectCompletion(leafCobra("activity [flags] [<pattern>]", "Cross-project activity feed: commits, agent runs, check transitions, deploys (newest first). Optional <pattern> scopes to one project; --news-json requires an exact registered name.",
			func(fs *pflag.FlagSet) {
				fs.IntP("limit", "n", 30, "Max events to show.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("news-json", false, "Emit the versioned exact-project news snapshot (default limit 5, max 50); requires one exact name and cannot combine with --json.")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes (commandem workbench new) in the cross-project feed; hidden by default.")
				fs.StringSlice("significance", nil, "Keep only events with this significance (comma list or repeatable): feature, maintenance, attention. Unset = no filter. Also honored by --news-json.")
				fs.StringSlice("kind", nil, "Keep only events of this kind (comma list or repeatable): commit, run, check, deploy. Unset = no filter. Also honored by --news-json.")
				fs.StringSlice("exclude-tag", nil, "Drop events from a project carrying this tag (comma list or repeatable); default: the attention_exclude_tags preference (research-fixture by default), so fixture projects also drop out of the unscoped feed. An explicit <pattern> naming such a project still shows it. Not applied to --news-json (an exact named project always shows).")
			}, cmdActivity)),
		leafCobra("comment [thread <project>|destination [project]|migrate-legacy|<event-id> <text...>]", "Comment on a durable local target thread, configure its destination default, migrate legacy Notes/comments, or comment on a legacy activity-feed event.",
			func(fs *pflag.FlagSet) {
				fs.Bool("list", false, "List recent comments across the feed instead of adding one.")
				fs.IntP("limit", "n", 30, "With --list: max comments to show.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("campaign-id", "", "With `thread`: target a durable c-xxxxxxxx Campaign id.")
				fs.String("mission-id", "", "With `thread`: target a durable m-xxxxxxxx Mission id.")
				fs.String("add", "", "With `thread`: add a local comment with this body.")
				fs.String("reply-to", "", "With thread --add: stable parent comment id.")
				fs.String("edit", "", "With `thread`: edit this stable local comment id; requires --body.")
				fs.String("delete", "", "With `thread`: tombstone this stable local comment id.")
				fs.String("body", "", "Replacement body for thread --edit.")
				fs.Bool("ensure", false, "With `thread`: create the empty canonical thread if absent.")
				fs.Bool("counts", false, "With thread <project>: emit content-free Project/Campaign/Mission comment counts in one read.")
				fs.String("destination-set", "", "With destination [project]: set local_only, local_and_tracker, or tracker_only (no project sets the global default).")
				fs.Bool("destination-clear", false, "With destination [project]: clear the project override, or the global default when no project is supplied.")
				fs.Bool("apply", false, "With `migrate-legacy`: perform the durable, backed-up migration (default is a dry-run preview).")
			}, cmdComment),
		leafCobra("control", "HTTP control surface (loopback-only, bearer-token, read-only verbs).",
			func(fs *pflag.FlagSet) {
				fs.String("listen", controlDefaultListen, "Host:port to bind. Must be loopback.")
				fs.String("token-file", "", "Path to a file whose contents are the required bearer token.")
				fs.String("rate", "60", "Per-IP request budget per minute.")
			}, cmdControl),
		withProjectCompletion(leafCobra("agents [<pattern>]", "List .claude/agents/*.md across registered projects; `agents <project> --rename <old> --to <new>` renames a subagent (e.g. the Admiral orchestrator); `--create`/`--edit`/`--delete <name>` author one (the Agents-center backend). `--shared` scopes to the shared persona library (list, `--create`/`--show`/`--edit`/`--delete`; delete prompts unless `--yes`), and `--with-shared` adds its unused names to a project listing. Agent Builder: `--templates`, `--create --template <slug>`, `--validate`, `--source <name>` (print the exact stored TOML/YAML/JSON, read-only), `--compile --engine <...>`, `--check`, `--import`/`--export --to managed-agents`, `--export --to managed-agents --deploy [--execute]` (originate + publish a local definition to Managed Agents), `--export --to outcome-gate` (stdout-only unreviewed manual draft), `--check-findings -` (stdin-only committed-location check), `--convert --to <toml|yaml|json>`.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("shared", false, "Scope to the shared persona library in the support directory (every project can use it): list it, or --create, --show, --edit, --delete one (delete prompts unless --yes). No project pattern.")
				fs.Bool("with-shared", false, "With a project listing: also list shared personas whose name that project does not use (a project file of the same name wins). Shared rows are read-only there.")
				fs.String("rename", "", "Rename this agent (by name/filename) in the given project.")
				fs.String("to", "", "New name for --rename; target for --export (managed-agents|outcome-gate|schedule-rule) or --convert (toml|yaml|json).")
				fs.String("show", "", "Print just this agent's instructions body (no frontmatter), read-only.")
				fs.String("create", "", "Create a new agent with this name in the given project. With --template: a commandem.agent v1 definition instead of the legacy frontmatter-only file.")
				fs.String("edit", "", "Edit this existing agent's frontmatter/instructions in the given project.")
				fs.String("delete", "", "Delete this agent from the given project.")
				fs.String("description", "", "With --create/--edit: the agent's description.")
				fs.String("model", "", "With --create/--edit: the agent's model override.")
				fs.String("tools", "", "With --create/--edit: comma-separated tool allowlist.")
				fs.String("instructions", "", "With --create/--edit: the agent's instructions body (Markdown).")
				fs.Bool("templates", false, "List built-in Agent Builder templates (commandem.agent v1). No project pattern needed.")
				fs.String("template", "", "With --create: instantiate this built-in template slug as the new agent definition.")
				fs.String("check-findings", "", "Read up to 1 MiB from stdin (-), check cited regular-file locations at one observed HEAD; nonzero for invalid report/location or unavailable evidence; no writes or bug-truth grading.")
				fs.String("template-gate", "", "Render the authored deep-researcher builtin gate/control bundle to stdout; requires --evidence-path. Unreviewed, not installed, no checker or agent run by this handler.")
				fs.String("evidence-path", "", "With --template-gate: explicit literal project-relative report path; no date/slug substitution, existence check or evidence read by the handler.")
				fs.String("check-name", "", "Check whether this typed agent name is usable and free (normalized the same way --create does: \"My Reviewer\" and my-reviewer are one agent). Read-only.")
				fs.String("set", "", "Edit these fields of an agent definition from a JSON patch on stdin ({\"description\":\"...\",\"tools.allow\":[\"read\"]}), keeping the source file's comments and encoding. Previews and validates by default; --apply writes.")
				fs.String("validate", "", "Validate this agent definition's schema, fleet policy, and outcome gate (if any).")
				fs.String("source", "", "Print this agent definition's exact stored TOML/YAML/JSON source, read-only (the Raw-toggle backend).")
				fs.String("compile", "", "Compile this agent definition for its engine target(s); dry-run preview unless --apply.")
				fs.String("engine", "", "With --compile: comma-separated claude,codex,gemini,antigravity,local, or all (default all). With --create --template: a single engine override.")
				fs.Bool("apply", false, "With --compile/--import: write the previewed files/definition instead of a dry-run preview.")
				fs.Bool("force", false, "With --compile --apply/--create --template: overwrite a hand-authored (unmarked) file. With --import --apply: replace an existing agent of the same name.")
				fs.Bool("check", false, "Audit every agent definition's compiled files for drift from their commandem:agent marker; exits 1 on drift.")
				fs.String("import", "", "Import a Managed Agents definition from this file (- for stdin) into the project.")
				fs.String("export", "", "Export this agent definition; --to managed-agents, --to outcome-gate for a stdout-only unreviewed manual draft, or --to schedule-rule for an unreviewed stage-rule draft (not installed or armed).")
				fs.Bool("yaml", false, "With --export --to managed-agents: emit YAML instead of JSON.")
				fs.String("output", "", "With --export --to managed-agents: write to this file instead of stdout.")
				fs.Bool("deploy", false, "With --export --to managed-agents: originate a fresh Managed Agents create-agent request from this LOCAL definition (never an imported one) instead of printing the export; dry-run preview unless --execute.")
				fs.Bool("execute", false, "With --deploy: create the agent on the one registered Managed Agents fleet surface and link its returned id as the default (dry-run preview without --execute).")
				fs.Bool("yes", false, "With --deploy --execute or --shared --delete: skip the confirmation prompt.")
				fs.String("convert", "", "Convert this agent definition to a different encoding; requires --to.")
				fs.String("encoding", "", "With --create --template/--import --apply: the new definition's encoding (toml, yaml, or json; default the agent_format preference).")
				fs.String("name", "", "With --import: override the imported definition's display name (and its derived slug).")
			}, cmdAgentsDispatch)),
		withProjectCompletion(leafCobra("skills [<pattern>]", "List .claude/skills across projects + user level; `skills new <name> [<pattern>]` scaffolds a SKILL.md + eval.toml; `skills install <name|dir|proj:name>` installs a builtin/published/fleet skill; `skills search`/`skills publish <dir>` use the marketplace.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("all", false, "Install target: every registered project.")
				fs.String("group", "", "Install target: projects in this group.")
				fs.String("tag", "", "Install target: projects with this tag.")
				fs.Bool("yes", false, "Skip the multi-project write confirmation.")
				// new: scaffold a SKILL.md + eval.toml.
				fs.Bool("apply", false, "With `new`: write the scaffolded files (default is a dry-run preview).")
				fs.Bool("user", false, "With `new`: target the USER level (~/.claude/skills) instead of a project.")
				fs.String("description", "", "With `new`: the skill's frontmatter description (default: a TODO placeholder).")
				// Registry client (search/publish):
				fs.String("registry", "", "Marketplace URL (else COMMANDEM_RECIPE_REGISTRY).")
				fs.String("as", "", "publish: override the skill name (default: the dir name).")
				fs.String("submitter", "", "publish: self-claimed submitter when unverified.")
				fs.Bool("anonymous", false, "publish: skip GitHub sign-in (submitter unverified).")
				fs.Bool("reauth", false, "publish: force a fresh GitHub device-flow sign-in.")
			}, cmdSkills)),
		newDoctorCobra(),
		withProjectCompletion(leafCobra("health [pattern]", "Audit engineering hygiene across registered projects.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("apply", false, "Auto-fix what's fixable (e.g. install pre-commit hooks).")
				fs.StringSlice("check", nil, "Scope to these check(s) by name (repeatable), e.g. --check claudemd_quality -- a fleet-wide rollup of just that check across every project. With --apply, also fix ONLY these. Empty = show/fix everything.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
				fs.String("ack-branch", "", "Acknowledge a deliberately-kept branch (needs a pattern matching ONE project); the trunk-based check then excludes it, reporting it as acked.")
			}, cmdHealth)),
		leafCobra("search [flags] <query>",
			"git grep across every registered project, in parallel. With --in and --replace, preview a literal cross-file replacement; --apply requires the preview hash.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("ext", "", "Restrict to files with this extension (e.g. .go, .swift).")
				fs.StringP("max", "n", "50", "Maximum matches per project (0 = unlimited).")
				fs.BoolP("i", "i", false, "Case-insensitive match.")
				fs.String("in", "", "Replacement scope: one project pattern (required with --replace).")
				fs.String("replace", "", "Preview replacing the literal query with this text; an empty value deletes it.")
				fs.Bool("apply", false, "Apply a replacement preview atomically; requires --expect.")
				fs.String("expect", "", "Plan hash printed by the replacement preview; rejects stale files/options.")
			}, cmdSearch),
		leafCobra("chatsearch [flags] <query>",
			"Full-text search across projects' conversation archives; --session searches one exact Claude/Codex/Gemini session.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.BoolP("i", "i", false, "Case-insensitive match (mirrors `search`).")
				fs.StringP("max", "n", "5", "Maximum matching turns shown per session (0 = all).")
				fs.String("role", "", "Restrict to one side: user or assistant.")
				fs.String("since", "", "Only sessions active within this window (Go duration, e.g. 168h).")
				fs.String("group", "", "Restrict to projects in this group.")
				fs.String("tag", "", "Restrict to projects with this tag.")
				fs.String("project", "", "Restrict to one project (name match).")
				fs.String("session", "", "Search an exact Claude/Codex/Gemini session ID across its readable transcript; missing/ambiguous IDs and read errors fail. Skips oversized records with positions; retains at most 1000 snippets, including --max=0, and reports truncation.")
			}, cmdChatsearch),
		leafCobra("repos",
			"Cross-project git-state rollup: which repos are dirty, ahead/behind origin, or carry extra branches. Parallel; read-only.",
			func(fs *pflag.FlagSet) {
				fs.Bool("all", false, "All registered projects (the default).")
				fs.String("group", "", "Restrict to a group.")
				fs.String("tag", "", "Restrict to a tag.")
				fs.Bool("dirty", false, "Only repos with uncommitted changes or unpushed commits.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdRepos),
		withProjectCompletion(leafCobra("stalled [flags] [<pattern>]",
			"List stuck sessions across providers and accounts; owned ones can `commandem nudge`, external ones adopt through the reported provider identity.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("outcomes", false, "Print the auto-continue outcome log instead (one line per continuation sent).")
				fs.IntP("n", "n", 20, "With --outcomes: how many recent lines to show.")
			}, cmdStalled)),
		withProjectCompletion(leafCobra("context [flags] <pattern> \"<query>\"",
			"Semantic retrieval over ONE project's code/docs (relevance-ranked; vs `search`'s exact grep).",
			func(fs *pflag.FlagSet) {
				fs.IntP("k", "k", 8, "Number of top regions to return.")
				fs.Bool("reindex", false, "Drop the cached embeddings and rebuild the index.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdContext)),
		withProjectCompletion(leafCobra("suggest [flags] <pattern> [query]",
			"Suggest your next chat message from a project's own tracked conversations (retrieval; --generate for a local model; --reply for smart-replies to the agent's last message).",
			func(fs *pflag.FlagSet) {
				fs.IntP("limit", "n", 5, "Number of suggestions to return.")
				fs.Bool("generate", false, "Synthesize fresh suggestions with a model (opt-in; routes cost-first, prefers on-device Apple/local -- free).")
				fs.Bool("reply", false, "Smart-replies to the agent's LAST message (target from stdin, else the newest session). Free-only unless --model is given.")
				fs.String("model", "auto", "Model for --generate/--reply (auto prefers on-device: apple|local before gemini|openai|claude).")
				fs.String("accept", "", "Record that you tapped this suggestion (re-ranks future retrieval toward what you pick); logs and exits.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdSuggest)),
		withProjectCompletion(leafCobra("quick [flags] <pattern>",
			"Quick-actions data for the chat composer: frequent prompts, saved templates, runnable scripts, and insertable context (--render/--run/--save for the write/execute paths).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("render", "", "Render this saved template with project context (--input fills {{input}}).")
				fs.String("input", "", "Text to substitute for {{input}} when rendering with --render.")
				fs.String("run", "", "Run exactly this declared script id (see the scripts section ids). Never a free-form command.")
				fs.Bool("yes", false, "Confirm running an outward-facing script (deploy_command).")
				fs.Duration("timeout", quick.DefaultScriptTimeout, "Bound on --run's execution (floor 1s, ceiling 10m).")
				fs.String("save", "", "Save stdin as a new saved quick message under this name.")
				fs.Bool("cached", false, "Serve the cached listing instantly (never reads transcripts or writes); cache is \"empty\" when none exists.")
				fs.String("agent", "", "Boost Frequent items from this agent (claude|codex|gemini); a ranking boost, never a filter. Also keys the cache.")
				fs.String("profile", "", "With --agent: boost items from this account profile. Also keys the cache.")
				fs.String("pin", "", "Pin an item by id (freq:..., saved:<name>, or a script id).")
				fs.String("unpin", "", "Remove a pin by id.")
			}, cmdQuick)),
		withProjectCompletion(leafCobra("monitor [pattern]",
			"HTTP health checks against projects with health_url configured.",
			func(fs *pflag.FlagSet) {
				fs.Bool("cached", false, "Read last recorded checks without HTTP requests or state writes (requires --json).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("watch", false, "Continuous monitoring (Ctrl-C to stop).")
				fs.String("interval", "60s", "Polling interval for --watch (floor 5s).")
				fs.Bool("history", false, "Show recent check history for the matched project.")
				fs.String("env", "", "Scope to one named [[environment]] (a project declaring none is unaffected).")
			}, cmdMonitor)),
		leafCobra("journal [show|marks|mark|enable|verify]", journalShortHelp, registerJournalFlags, cmdJournal),
		leafCobra("observe",
			"Concurrent operational snapshot for the Bridge: runs, approvals, fleet, capacity, health, notifications, and receipts.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the complete machine-readable Bridge snapshot.")
				fs.IntP("n", "n", 50, "Maximum recent receipts (0 = omit receipts).")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes (commandem workbench new) in the health signals; hidden by default.")
				fs.Bool("include-unregistered", false, "Include health.json entries for names that are not registered projects (removed lanes, renamed or archived projects); hidden by default, never deleted.")
			}, cmdObserve),
		withProjectCompletion(leafCobra("instructions [check|trust|accept] [pattern] [file|event-id]",
			"Track agent instruction and memory files (CLAUDE.md, AGENTS.md, GEMINI.md); `check` attributes outside edits from evidence (dry run unless --apply); `trust` marks a cloned file as yours; `accept` clears an alert (preview unless --apply).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("apply", false, "Record the changes (check), mark the file as yours (trust) or clear the alert (accept).")
			}, cmdInstructions)),
		leafCobra("decision [record|forget] [-]",
			"Keep the owner's decisions in a local log: record one (JSON on stdin) or forget some. Refused inside an agent run.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("privacy", "", "With record: the chat's privacy mode; incognito and strict record nothing.")
				fs.String("id", "", "With forget: the decision id (d-xxxxxxxx).")
				fs.String("since", "", "With forget: every decision at or after a date (2026-12-10), an RFC 3339 time or a duration back from now (72h).")
				fs.Bool("all", false, "With forget: every decision.")
				fs.Bool("yes", false, "With forget: skip the confirmation prompt.")
			}, cmdDecision),
		leafCobra("attention-feedback [record|report|replay|acks]",
			"Record the owner's verdict on an attention flag (Not for me, Should have flagged me), report weekly false flags per rule, replay the local corpus through the attention rules, and list the turns marked Not for me (acks). Never changes policy.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("label", "", "With record: false_flag (Not for me) or missed_ask (Should have flagged me).")
				fs.String("turn", "", "With record: the turn id (required).")
				fs.String("agent", "", "With record: the chat's agent.")
				fs.String("chat-project", "", "With record: the project the chat belongs to.")
				fs.String("rule", "", "With record: the rule that fired (derived from the text when empty).")
				fs.String("source-item-kind", "", "With record: the source kind of the Needs-you pill, when known.")
				fs.String("privacy", "standard", "With record: the chat's privacy mode; incognito and strict store no text.")
				fs.Bool("ended-early", false, "With record: the turn ended early (limit, error or stop).")
				fs.Bool("text-stdin", false, "With record: read the message text from stdin (redacted before it is stored).")
				fs.Int("weeks", 4, "With report: how many weeks to count, including this one.")
			}, cmdAttnFeedback),
		withProjectCompletion(leafCobra("links [pattern]",
			"Run each project's links_check_command + report broken links (--install schedules it).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("install", false, "Install a launchd agent that runs the routine on a schedule.")
				fs.Bool("uninstall", false, "Remove the link-check launchd agent.")
				fs.Duration("interval", 24*time.Hour, "Schedule cadence for --install (default 24h).")
			}, cmdLinks)),
		withProjectCompletion(leafCobra("vulns [pattern]",
			"Scan projects' declared dependencies for known vulnerabilities via OSV-Scanner (route, never rebuild). Critical/high findings raise attention (--install schedules it).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("watch", false, "Continuous scanning (Ctrl-C to stop).")
				fs.String("interval", "24h", "Polling interval for --watch, or schedule cadence for --install (floor 1m for --watch).")
				fs.Bool("install", false, "Install a launchd/systemd agent that runs the scan on a schedule (default 24h).")
				fs.Bool("uninstall", false, "Remove the dependency-scan launchd/systemd agent.")
			}, cmdVulns)),
		withProjectCompletion(leafCobra("codescan [pattern]",
			"Scan projects' source CONTENT for dangerous patterns (eval/exec injection, unsafe deserialization, shell injection, XSS sinks, disabled TLS verification, weak crypto, hardcoded credentials). Critical/high findings raise attention.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("diff", false, "Scan only files with uncommitted changes (working tree + staged) instead of the whole tracked tree.")
			}, cmdCodescan)),
		leafCobra("notify", "Watch the attention bucket and send macOS notifications.",
			func(fs *pflag.FlagSet) {
				fs.String("interval", "30s", "Polling interval (floor 5s).")
				fs.Bool("install", false, "Install a launchd agent so the notifier runs at login.")
				fs.Bool("uninstall", false, "Remove the notifier launchd agent.")
			}, cmdNotify),
		leafCobra("triggers", "Declarative reactions to attention events (notify/slack/enqueue; dry-run unless --watch).",
			func(fs *pflag.FlagSet) {
				fs.Bool("watch", false, "Arm the rules: fire actions on attention-entry transitions (user-started).")
				fs.Bool("install", false, "Explicitly arm the watcher across login using the user service manager.")
				fs.Bool("uninstall", false, "Stop and remove the installed automation watcher.")
				fs.Bool("init", false, "Scaffold an example triggers.toml in the support dir.")
				fs.Bool("force", false, "With --init: overwrite an existing triggers.toml.")
				fs.Duration("interval", 30*time.Second, "With --watch: polling cadence (floor 250ms).")
				fs.Bool("json", false, "Emit machine-readable JSON (dry-run).")
			}, cmdTriggers),
		leafCobra("automations", "Versioned triggers, schedules, effects, quota posture, and exact-revision history.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the machine-readable Automations workspace contract.")
				fs.Int("history", 100, "Maximum recent exact-revision events (0 = all retained).")
				fs.String("run", "", "Preview one automation against its current project scope.")
				fs.Bool("apply", false, "With --run: perform the closed-set effect after preview.")
			}, cmdAutomations),
		leafCobra("pair", "Pair a phone with the web surface: print a QR + one-time code that mints a per-device revocable token.",
			func(fs *pflag.FlagSet) {
				fs.String("name", "", "Suggested device name (e.g. iPhone).")
				fs.String("url", "", "The URL the device should dial (default: https:// on the Tailscale MagicDNS name, else <hostname>.local:7375).")
				fs.Bool("http", false, "Hand out a plain http:// URL on this Mac's Tailscale address instead of https://. Plain HTTP works only over Tailscale or on this Mac.")
				fs.Bool("list", false, "List paired devices.")
				fs.String("revoke", "", "Revoke the device with this name.")
				fs.Bool("json", false, "Emit the pairing url/code/payload/expiry as JSON (for a GUI to render its own QR) instead of the ANSI QR.")
				fs.Bool("show-url", false, "Print the URL a phone should dial (Tailscale MagicDNS else <hostname>.local:7375) and exit, without arming a code.")
				fs.Bool("loopback-only", false, "Restrict the pairing code and resulting token to loopback connections. Requires a literal loopback --url.")
				fs.String("scope", "", "Device scope: read (status only) or dispatch (also mutating actions, capped by the server's --allow-dispatch). Default read.")
				fs.Bool("web", false, "Encode an https://<url>/pair?c=<code> QR for the web client instead of the iOS app's commandem:// deep link; any phone camera can scan it.")
			}, cmdPair),
		leafCobra("yolo", "YOLO for Custom auto tabs: status, off (ends every grant), on (says where to turn it on in the app; refused inside an agent run or plugin).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the machine-readable object.")
			}, cmdYOLO),
		leafCobra("link", "Link a phone signed in to your Commandem account with one click on this Mac: status, pending requests, allow or deny, and the local setting.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the machine-readable object.")
				fs.String("scope", "", "With allow: read (default) or dispatch. The owner chooses; the phone never does.")
				fs.Bool("enable", false, "With config: turn on linking through the Commandem account (off by default).")
				fs.Bool("disable", false, "With config: turn linking off.")
				fs.String("service-url", "", "With config: the account service origin (https).")
				fs.String("account-id", "", "With config or keygen: the signed-in account id.")
				fs.String("mac-device-id", "", "With config: this Mac's id at the account service.")
				fs.Bool("sign-out", false, "With config: forget the account (linking then refuses everything).")
				fs.String("name", "", "With keygen: the device name to register.")
				fs.String("role", "", "With keygen: mac (default) or phone.")
			}, cmdLink),
		leafCobra("web", "Serve a mobile-responsive web dashboard for project status and dispatch.",
			func(fs *pflag.FlagSet) {
				fs.String("listen", webDefaultListen, "Explicit host:port to bind (e.g. 0.0.0.0:7375). Default: this Mac and Tailscale only.")
				fs.Bool("listen-lan", false, "Also accept devices on your local network (binds all interfaces; they must use HTTPS). Default off.")
				fs.String("port", "", "Port for the default binds (default 7375). 0 binds this machine only on a free port and reports it.")
				fs.String("addr-file", "", "Write the bound host:port to this file (0600) once listening.")
				fs.String("token-file", "", "Path to a file whose contents are the required bearer token.")
				fs.String("interval", "5s", "Status refresh interval.")
				fs.Bool("allow-dispatch", false, "Enable the mutating dispatch endpoint (ack/snooze/open/run/stop). Off = status-only.")
				fs.Bool("events", false, "Serve the live change-notification stream (ConnectRPC, notify-only; clients refetch on a change). Off = the path is a 404.")
				fs.Bool("rotate-cert", false, "Replace the HTTPS certificate key, print the new pin and exit. Every paired device must pair again.")
				fs.Bool("yes", false, "With --rotate-cert: do not ask for confirmation.")
			}, cmdWeb),
		withProjectCompletion(leafCobra("diff [flags] [<pattern>]",
			"Show uncommitted changes across all (or one) registered project(s).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("stat", false, "Show diffstat summary only.")
				fs.Bool("all", false, "Include clean projects in the output.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
				fs.String("branch", "", "Show one branch (merge base with HEAD through <ref>) as a per-file diff for <pattern>. With --json: key branch_diff.")
			}, cmdDiff)),
		withProjectCompletion(leafCobra("pull [flags] [<pattern>]",
			"Run git pull across all (or one) registered project(s).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("rebase", false, "Use git pull --rebase.")
				fs.Bool("dry-run", false, "Fetch and show incoming commits without merging.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
			}, cmdPull)),
		withProjectCompletion(leafCobra("time [flags] [<pattern>]",
			"Estimated time per project from git commit clustering.",
			func(fs *pflag.FlagSet) {
				fs.String("period", "7d", "Lookback period (e.g. 7d, 30d, 168h).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
			}, cmdTime)),
		leafCobra("digest",
			"Weekly work summary across registered projects (workbenches hidden by default).",
			func(fs *pflag.FlagSet) {
				fs.String("period", "7d", "Lookback period (e.g. 7d, 30d, 168h).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("tag", "", "Filter to projects with this tag.")
				fs.String("group", "", "Filter to projects in this group.")
				fs.String("send", "", "Delivery method: ntfy or email.")
				fs.Bool("include-workbenches", false, "Include agent-workbench lanes in the digest; hidden by default.")
			}, cmdDigest),
		leafCobra("week",
			"One concurrent weekly snapshot: needs-you inbox, roadmap candidates, verified completions, reminders, usage, and digest.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the complete machine-readable Week snapshot.")
				fs.String("week", "", "Select an ISO week (YYYY-Www) or an offset such as -1 or +1.")
				fs.String("month", "", "Read a calendar month (YYYY-MM).")
				fs.String("commit", "", "Commit a roadmap Mission using <project>@m-id or legacy <project>#<n>.")
				fs.String("uncommit", "", "Remove a roadmap Mission using <project>@m-id or legacy <project>#<n>.")
				fs.Bool("rollover", false, "Carry unfinished prior-week commitments into the current Week (explicit; never automatic).")
			}, cmdWeek),
		leafCobra("capacity", "Report room to start a lane from build slots, disk, workbenches and cached weekly usage.",
			func(fs *pflag.FlagSet) { fs.Bool("json", false, "Emit a named capacity object.") }, cmdCapacity),
		leafCobra("plan",
			"Cross-project planning snapshot: roadmaps, Week commitments, needs-you work, and provider capacity.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the machine-readable Plan snapshot and coverage details.")
			}, cmdPlan),
		leafCobra("gate <list|draft|show|validate|resolve|preflight|chat-create|chat-check|chat-debrief> <project>",
			"Catalog and preflight Gate contracts, or create isolated Mission chat workspaces, check their captured changes and read chat Debriefs; never starts a provider turn.",
			func(fs *pflag.FlagSet) {
				fs.String("id", "", "Contract id under .commandem/gates (default.json or the only contract when omitted).")
				fs.String("agent", "claude", "Provider identity for chat-create; no provider is started.")
				fs.String("account", "default", "Provider account identity for chat-create.")
				fs.String("file", "", "Project-relative contract path; overrides --id.")
				fs.Bool("json", false, "Emit machine-readable JSON (show preserves unknown additive fields).")
				fs.Duration("max-age", 24*time.Hour, "Maximum age of a passed preflight before readiness becomes stale.")
				fs.Bool("apply", false, "Save preflight evidence into the contract (default: no writes).")
				fs.Bool("no-write", false, "Deprecated: preflight defaults to no writes; overrides --apply.")
				fs.Bool("execution", false, "Also run each controlled check once against the real checkout (runs the real command) and report missing inputs.")
			}, cmdGate),
		leafCobra("metrics",
			"Report local, content-free lifecycle coverage, export a redacted diagnostic bundle, or derive read-only Plan/Week outcomes.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the versioned interaction-evidence report.")
				fs.String("family", "", "Limit coverage to approval, app, chat, mobile, notification, planning, suggestion, or voice.")
				fs.Bool("verify-installed", false, "Check whether the exact installed app release has launch, ready, and first-usable field evidence without opening it.")
				fs.Bool("ops", false, "Report fleet operations metrics (landings, lanes, account pace, support-dir size); each field names its source.")
				fs.Bool("reliability", false, "Report joined approval/mobile/voice/app outcomes, incomplete lifecycles and latency sample counts (read-only).")
				fs.String("report-privacy", "standard", "With --reliability: standard or strict aggregate, or incognito (suppress reads).")
				fs.String("export", "", "Atomically write a redacted diagnostic bundle to this path with mode 0600.")
				fs.Int("max-events", interactionevents.DefaultExportMaxEvents, "With --export: maximum newest events to include (1-20000).")
				fs.String("planning", "", "Derive read-only Plan/Week outcomes for one project from committed roadmap history.")
				fs.String("week", "", "With --planning: ISO week YYYY-Www (default current week).")
			}, cmdMetrics),
		leafCobra("replay <run-id>",
			"Reconstruct one run's bounded causal timeline from durable runs, transcripts, policy, gates, limits, and receipts.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the versioned replay read model.")
				fs.Int("max-events", 2000, "Maximum projected events (1-50000).")
				fs.String("compare", "", "Structurally align a second run without claiming a measured effect.")
			}, cmdReplay),
		leafCobra("context-inspect <run-or-session-id> [turn]",
			"Inspect the bounded, redacted context manifest captured at one model-request boundary.",
			func(fs *pflag.FlagSet) {
				fs.String("fork-experiment", "", "Freeze a no-spend paired contrast that removes this context entry.")
			}, cmdContextInspect),
		withProjectCompletion(leafCobra("limits [test|set] [<project>]",
			"Show exhaustion, near-limit preparation, and handback rules with each field's source; simulate a quota window or set scoped JSON on stdin.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("window", "unknown", "With test: five_hour, seven_day, daily, or unknown.")
				fs.String("agent", "", "With test: provider identity to display.")
				fs.String("account", "", "With test: account identity to display.")
				fs.String("on-limit", "", "Session override: wait, failover, queue, or stop.")
				fs.Duration("wait-quota", 6*time.Hour, "Session override: wait for a known reset, at most this long.")
				fs.Bool("primary", false, "With set [<project>]: proceed even though cwd is a different git worktree of the same repository than the resolved project.")
			}, cmdLimits)),
		withProjectCompletion(leafCobra("privacy [show|scan|evaluate] <project>",
			"Inspect project privacy policy, run a bounded local sensitivity scan, or preview a Profile-aware data-use decision without launching.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit a content-free machine-readable result.")
				fs.StringSlice("path", nil, "Project-relative file or directory to scan (repeatable; default: bounded workspace scan).")
				fs.Int("max-files", 2000, "Maximum regular text files to inspect.")
				fs.Int64("max-mb", 20, "Maximum total MiB to inspect.")
				fs.String("agent", "", "With evaluate: provider (defaults to project preference, then claude).")
				fs.String("account", "", "With evaluate: named account (default: inherited default account).")
				fs.String("mode", "standard", "With evaluate: privacy mode to preview (standard|incognito|strict).")
				fs.String("text-file", "", "With evaluate: preview THIS text (a file path, or - for stdin) so the preview agrees with the send. Without it the preview scans an empty prompt and says nothing about a message.")
				fs.String("authorship", "", "With evaluate --text-file: who composed it (owner_composed, owner_relayed, automatic, relayed, agent, unknown). Default unknown.")
			}, cmdPrivacy)),
		withProjectCompletion(leafCobra("reviews [flags] [<pattern>]",
			"Show GitHub PRs awaiting your review across all (or one) registered project(s).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdReviews)),
		leafCobra("inbox [flags]",
			"Unified review inbox: ONE urgency-ranked list of everything fleet-wide that needs you (tool approvals, agent plans, killed/failed/worktree runs, PRs awaiting review).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("swarm", "", "Filter to one squadron's runs/items; id, id prefix or name.")
				fs.Bool("no-prs", false, "Skip the GitHub PR fan-out (no network; approvals + runs only).")
				fs.String("kind", "", "Show only one kind: approval, plan, blocked, reminder, killed, review, run, conflict.")
				fs.String("since", "", "Recency window before the journal cut-over and for successful runs/notifications (Go duration; default 48h); post-cut-over failures wait for confirmed acknowledgment.")
				fs.Bool("next", false, "Navigation only: print the next item waiting on you, in Home order, as \"2 of 7: why\". --json adds every row, per-source status (a failed source is named, never read as empty) and muted_count. Nothing is approved, dismissed or run.")
				fs.String("after", "", "With --next: the id of the item you were last on; the item after it is returned, wrapping to the first.")
			}, cmdInbox),
		withProjectCompletion(leafCobra("deps [flags] [<pattern>]",
			"Show which registered projects depend on each other.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdDeps)),
		leafCobra("tags", "List all tags in use across registered projects with counts.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdTags),
		withProjectCompletion(leaf("tag [add|rm|set] <project> <tag...>", "Edit a project's tags in the registry index.", cmdTag)),
		leaf("group [ls|create|add|rm|delete|rename|edit|show] ...", "Manage first-class project groups (named collections of projects).", cmdGroup),
		leafCobra("smartgroup [ls|add|rm|test] ...", "Filter-defined project groups: named expressions over snapshot fields (dirty, attention, tag:client, ahead>2) every shell renders as a sidebar section.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON (ls/test).")
			}, cmdSmartgroup),
		leafCobra("workspace [ls|use|new|rename|add|drop|rm|export|import] ...", "Purpose-scoped workspaces: while one is ACTIVE, every surface (status/sidebar/stream/menubar) shows ONLY its projects -- a scoped instance without a separate registry. `--all-workspaces` (any verb) bypasses. See also: group, smartgroup.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON (ls).")
				fs.Bool("clear", false, "With use: deactivate (show all projects).")
				fs.String("smartgroup", "", "With new: an expression defining dynamic membership (e.g. \"tag:client and dirty\").")
				fs.String("theater", "", "With new: define membership by a registry theater (live, via registry.ProjectsInTheater; mutually exclusive with --smartgroup).")
				fs.Bool("scope-memory", false, "With new: scope recall/memory reads to this workspace's members (opt-in isolation).")
				fs.String("output", "", "With export: write the workspace bundle to this file (else stdout).")
				fs.Bool("no-memory", false, "With export: omit the scoped memory lessons from the bundle.")
			}, cmdWorkspace),
		withProjectCompletion(leafCobra("recipe [ls|show|versions|run|add|rm|export|import|search|install|publish] ...", "Reusable prompt library: render a curated/your-own template with project context; search/install/publish to a registry.",
			func(fs *pflag.FlagSet) {
				fs.String("agent", "", "Worker agent override (empty = role binding).")
				fs.Bool("json", false, "Emit machine-readable JSON (ls/show).")
				fs.StringArray("var", nil, "With run: a key=value substitution (repeatable).")
				fs.String("desc", "", "With add: a one-line description.")
				fs.String("text", "", "With add: the template text inline.")
				fs.String("file", "", "With add: read the template from a file.")
				fs.Bool("force", false, "With import: overwrite an existing recipe of the same name.")
				fs.String("registry", "", "With search/install/publish: the registry base URL (or COMMANDEM_RECIPE_REGISTRY).")
				fs.String("as", "", "With publish: the recipe name (default: the filename).")
				fs.String("submitter", "", "With publish: your name/handle for provenance (used only when --anonymous or no GitHub app is set; otherwise the registry derives a verified GitHub login).")
				fs.Bool("anonymous", false, "With publish: skip GitHub sign-in; submit with --submitter (unverified).")
				fs.Bool("reauth", false, "With publish: force a fresh GitHub device-flow sign-in (ignore the cached token).")
				fs.Bool("yes", false, "With install: skip the confirmation prompt.")
				// FLEET-BROADCAST flags (`recipe run <name> --all|--group|--tag`):
				// render + dispatch the recipe across a set of projects via the
				// guarded orchestrate fan-out. Mirror the orchestrate knobs.
				fs.Bool("all", false, "With run: broadcast the recipe across every registered project (isolated worktree runs).")
				fs.String("group", "", "With run: broadcast across the named group.")
				fs.String("tag", "", "With run: broadcast across projects carrying the tag.")
				fs.String("theater", "", "With run: broadcast across every project whose commandem.toml declares a Campaign in this theater (composes with --tag/--group/--projects as an intersection; unknown theater is refused, naming the ones that exist).")
				fs.String("projects", "", "With run: broadcast across this explicit comma-separated project list (the app's Pinned broadcast passes its pinned set here).")
				fs.Bool("execute", false, "With run --all/--group/--tag/--projects: actually dispatch (default dry-run).")
				fs.String("name", "", "With run --execute across projects: name this squadron (shown by queue/kill --swarm; default derives from the goal).")
				fs.String("swarm-id", "", "Internal: reuse a swarm id minted by a --detach parent.")
				_ = fs.MarkHidden("swarm-id")
				fs.Int("fanout", 3, "With run --all/--group/--tag: max concurrent project runs.")
				fs.Int("max-turns", 25, "With run --all/--group/--tag: per-project turn cap.")
				fs.Float64("max-budget-usd", 10, "With run --all/--group/--tag: per-project budget cap.")
				fs.String("model", "", "With run --all/--group/--tag: claude model override.")
				fs.String("effort", "", "With run --all/--group/--tag: claude effort override.")
				fs.String("verify", "", "With run --all/--group/--tag: gate completion on this check passing.")
				fs.StringArray("allow", nil, "With run --all/--group/--tag: lift a denylisted tool for the run (repeatable).")
				fs.Bool("allow-web", false, "With run --all/--group/--tag: allow web fetch (WebFetch/curl/wget) during the run.")
			}, cmdRecipe)),
		leafCobra("registry [serve|queue|approve|reject|rekey] ...", "Run the self-hostable artifact registry (serve) or moderate submissions (queue/approve/reject/rekey).",
			func(fs *pflag.FlagSet) {
				fs.String("listen", "127.0.0.1:7378", "With serve: host:port to bind.")
				fs.String("dir", "", "With serve: registry data dir (default: <support>/recipe-registry).")
				fs.String("token-file", "", "Admin bearer-token file (serve: enables moderation; queue/approve/reject/rekey: required).")
				fs.Int("rate", 30, "With serve: max submissions per minute per IP.")
				fs.Bool("trust-proxy", false, "With serve: read the client IP from the edge proxy's header (ONLY behind a trusted TLS proxy; else spoofable).")
				fs.String("registry", "", "With queue/approve/reject/rekey: the registry base URL (or COMMANDEM_RECIPE_REGISTRY).")
				fs.String("note", "", "With reject: a reason recorded on the submission.")
				fs.Bool("plugin", false, "With approve/reject: moderate a PLUGIN version (shows capabilities + source, confirms).")
				fs.String("version", "", "With --plugin: the pending version to moderate (needed when several pend).")
				fs.Bool("override-lint", false, "With --plugin approve: approve despite RED lint findings (deliberate, greppable).")
				fs.Bool("skill", false, "With approve/reject: moderate a SKILL (shows the measured verdict state first).")
				fs.Bool("override-unmeasured", false, "With --skill approve: approve an UNMEASURED or measured-HURTS skill (the measured-DB gate; deliberate, greppable).")
				fs.Bool("yes", false, "With --plugin approve: skip the confirmation prompt.")
			}, cmdRegistry),
		leafCobra("store <screenshots <dir>|screenshots --check|play-upload <manifest>|play-release <bundle.aab>>",
			"Play store assets: rule-check and record a screenshot capture, check it for staleness, diff and push the Play listing, or ship a signed bundle to the internal or alpha track.",
			func(fs *pflag.FlagSet) {
				fs.Bool("apply", false, "With <dir>: strip alpha and write manifest.json (default is a dry run that only reports).")
				fs.String("app-version", "", "With --apply: the app version recorded in the manifest.")
				fs.String("git-commit", "", "With --apply: the git commit the app was built from, recorded in the manifest.")
				fs.Bool("check", false, "Report whether the newest manifest predates the latest Android UI change (exit 1 when stale).")
				fs.String("root", "", "With --check: the captures folder (default: <support>/store-assets/play).")
				fs.String("package", "", "play-upload and play-release: the Play package (default: package in store/play/app.toml).")
				fs.String("source", "", "play-upload and play-release: the store source dir holding app.toml (default: store/play in this checkout).")
				fs.String("key-file", "", "play-upload and play-release: Google service-account JSON key file (must be mode 0600). Default: the macOS Keychain.")
				fs.String("keychain-service", "", "play-upload and play-release: Keychain service holding the key (default commandem-play-service-account, account default).")
				fs.Bool("execute", false, "play-upload and play-release: change Play and commit (prompts; refused in agent runs and plugins). Default is a read-only dry run.")
				fs.Bool("yes", false, "play-upload and play-release --execute: skip the confirmation prompt.")
				fs.String("track", "internal", "play-release: the track to release to (internal or alpha; production and beta are refused).")
				fs.String("notes", "", "play-release: a file holding the en-US release notes (500 characters at most).")
				fs.String("notes-text", "", "play-release: the en-US release notes as text (500 characters at most).")
				fs.Bool("json", false, "Emit machine-readable JSON under the store_screenshots, play_upload or play_release key.")
			}, cmdStore),
		leafCobra("cost [flags] [<pattern>]",
			"Provider account reported run cost plus separately labelled Claude transcript list-price estimates.",
			func(fs *pflag.FlagSet) {
				fs.String("period", "", "Lookback period (e.g. 7d, 30d, 168h). Empty = all time.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdCost),
		withProjectCompletion(leafCobra("tokens [flags] [<pattern>]",
			"Provider account reported run tokens plus Claude archive session/model analysis with estimated list-price cost.",
			func(fs *pflag.FlagSet) {
				fs.String("period", "", "Lookback period (e.g. 7d, 30d, 168h, or today for since local midnight). Empty = all time.")
				fs.Bool("all-agents", false, "Add an all_agents object: what the project really used across Claude (main + subagent transcripts), every registered Codex home and Gemini, "+
					"windowed by event timestamp, de-duplicated by message/cumulative-counter identity and attributed to the base project by working directory "+
					"(git common dir, registry, pruned-workbench naming; the rest is reported unattributed). Per-agent/Profile rows, cache-read share, per-source coverage "+
					"(not_read/unknown, never zero) and the size of each double-counting effect. Dollars are Claude-only. The first run reads every transcript (tens of seconds for 30 days) "+
					"and later runs re-read only changed files.")
				fs.Bool("cache-only", false, "With --all-agents: use cached transcript summaries only and never open a transcript, including the legacy session analysis, which is skipped (safe on a render path). Totals are a lower bound; files without a fresh entry are listed as pending.")
				fs.Bool("archive-only", false, "With --all-agents: skip the legacy Claude session analysis (its by_project/by_session/by_model/total stay empty) and add a receipts object (per-run and per-Mission run-reported tokens, cost, turns and duration from finished-run receipts). Transcripts are still read and cached. This is the Usage pane's call.")
				fs.Bool("by-session", false, "Break down by session (task); the default for a single project.")
				fs.Bool("by-model", false, "Break down by model family (Opus/Sonnet/Haiku).")
				fs.IntP("top", "n", 0, "Limit the by-session view to the top N (default 20).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdTokens)),
		withProjectCompletion(leafCobra("waste [flags] [<pattern>]",
			"Flag Claude sessions with model-tier overspend (model OUTRANKS what the router would pick) or a low cache-hit rate (below what the session's turn count should plausibly achieve). Observation-only; high-confidence by default, --all adds medium. See `tokens`/`route`.",
			func(fs *pflag.FlagSet) {
				fs.String("period", "", "Lookback period (e.g. 7d, 30d, 168h). Empty = all time.")
				fs.Bool("all", false, "Also show noisier medium-confidence (one-tier) findings, not just high-confidence.")
				fs.IntP("top", "n", 0, "Limit the shown list to the top N by estimated waste (default 20).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdWaste)),
		leafCobra("webhook", "Receive GitHub webhook POSTs and invalidate project cache on events.",
			func(fs *pflag.FlagSet) {
				fs.String("secret-file", "", "Path to a file containing the GitHub webhook shared secret.")
				fs.String("listen", webhookDefaultListen, "Host:port to bind.")
			}, cmdWebhook),
		leafCobra("mcp", "Attach ANY MCP server to a project (`mcp add|ls|rm <project>`), serve a token-scoped read-only HTTP endpoint (`mcp remote add|ls|revoke|serve`; off by default, loopback), search the official MCP registry (`mcp search <query>`), or run commandem's own MCP server over stdio (bare; --install-desktop wires Claude Desktop).",
			func(fs *pflag.FlagSet) {
				fs.Bool("install-desktop", false, "Add commandem to Claude Desktop's MCP config and exit.")
				fs.Bool("uninstall-desktop", false, "Remove commandem from Claude Desktop's MCP config and exit.")
				fs.Bool("print-config", false, "Print the Claude Desktop MCP config block (for manual paste) and exit.")
				fs.Bool("json", false, "Emit machine-readable JSON (mcp ls / mcp search / mcp add --bundle).")
				fs.Bool("force", false, "Replace an existing server of the same name (mcp add).")
				fs.StringArray("header", nil, "Header for a REMOTE MCP server, repeatable (mcp add), e.g. --header 'Authorization: Bearer <tok>'.")
				fs.String("bearer", "", "Shorthand for --header 'Authorization: Bearer <token>' on a remote MCP server (mcp add).")
				fs.StringArray("env", nil, "Declare an env var NAME a stdio MCP server needs, repeatable (mcp add); writes only a ${NAME} reference, never a value.")
				fs.String("host", "", "Hostname for a per-instance preset that needs one, e.g. gitlab (mcp add); bare hostname only, no scheme/path.")
				fs.String("tools", "", "Server-enforced allowlist of tool names for the stdio server (comma-separated, e.g. status,roadmap,board,recall,search,context). Empty = every non-excluded tool (today's default). A hard floor (open, board_post, monitor, approvals, plugin_*) is refused even if named.")
				fs.String("projects", "", "Server-enforced allowlist of registered project names the stdio server's project-scoped tools/resources/prompts may touch (comma-separated, or \"*\" for fleet-wide). Empty = every registered project (today's default).")
				fs.String("agent", "", "Which agent's config to write (mcp add): claude (default), codex, gemini, or all.")
				fs.String("bundle", "", "A named starter group of verified presets to add in one call (mcp add <project> --bundle <name>; see mcp catalog).")
				fs.Bool("apply", false, "Write the bundle's servers (mcp add --bundle); without it, the bundle is previewed only.")
				fs.IntP("limit", "n", 10, "Max results (mcp search).")
				fs.String("ttl", "", "Token lifetime such as 720h (mcp remote add); default never expires.")
				fs.String("listen", "", "Host:port for the remote MCP endpoint (mcp remote serve); default 127.0.0.1:7376 (loopback).")
				fs.Bool("allow-dispatch", false, "Required to start the remote MCP endpoint (mcp remote serve); acknowledges that status, memory and board text leave this process.")
				fs.Bool("allow-external", false, "Allow a non-loopback --listen address (mcp remote serve); also needs --tls-cert/--tls-key or --insecure-http.")
				fs.String("tls-cert", "", "TLS certificate file for the remote MCP endpoint (mcp remote serve); give with --tls-key.")
				fs.String("tls-key", "", "TLS private key file for the remote MCP endpoint (mcp remote serve); give with --tls-cert.")
				fs.Bool("insecure-http", false, "Allow --allow-external over plain HTTP (mcp remote serve); the bearer token crosses the network in the clear. Only behind a TLS-terminating tunnel you control.")
				fs.String("origin", "", "The one Origin header value the remote MCP endpoint accepts (mcp remote serve); default refuses any Origin header.")
				fs.Bool("dry-run", false, "Preview without writing or binding (mcp remote add|revoke|serve).")
				fs.Bool("yes", false, "Skip the confirmation prompt (mcp remote revoke).")
			}, cmdMCP),
		withProjectCompletion(leafCobra("stash [flags] [<pattern>]",
			"Show git stashes across all (or one) registered project(s).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdStash)),
		withProjectCompletion(leafCobra("notes [flags] [<pattern> [text...]]",
			"Per-project scratchpad: append, show, or clear timestamped notes.",
			func(fs *pflag.FlagSet) {
				fs.Bool("clear", false, "Clear all notes for the matched project.")
				fs.Bool("json", false, "Emit a project's notes as JSON (the app's Notes pane).")
			}, cmdNotes)),
		withProjectCompletion(leafCobra("roadmap [flags] <pattern>",
			"Show or edit a project's roadmap: its Campaigns and the Missions that support them.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the roadmap (Campaigns + Missions) as JSON.")
				fs.String("onto", "main", "Target branch for roadmap port <workbench-project>.")
				fs.Bool("keep-both", false, "With the repair action (roadmap repair <pattern>): resolve merge conflict markers by keeping both sides, only when each side appended complete Mission or Campaign blocks inside the roadmap; dry run unless --apply.")
				fs.String("sort", "order", "With --json: sort the emitted Missions -- name (by title), status (now->next->later->done), or order (authored order, the default).")
				fs.String("add", "", "Append a Mission with this title.")
				fs.String("design", "", "Design path/URL with --set/--set-campaign; otherwise Mission N to print.")
				fs.Bool("approve-design", false, "Approve the current design body (owner only, with --set N).")
				fs.Bool("force", false, "Allow moving to now with an unapproved design; records a comment.")
				fs.Int("set", 0, "Edit Mission N (1-indexed): --status/--title/--note/--supports.")
				fs.String("expect-id", "", "With --set N: refuse unless Mission N has this durable id (m-xxxxxxxx), so a list that moved since the index was read is never edited by position.")
				fs.Int("rm", 0, "Remove Mission N (1-indexed).")
				fs.Int("pin", 0, "Pin Mission N (1-indexed). Owner view state in the support dir, not written to commandem.toml; survives reorders.")
				fs.Int("unpin", 0, "Unpin Mission N (1-indexed).")
				fs.Int("move", 0, "Move Mission N (1-indexed)...")
				fs.String("to", "", "...to position M (1-indexed) with --move; with migrate-store, the store directory to copy the roadmap into.")
				fs.Bool("remove-in-tree", false, "With migrate-store --apply: after the verified copy, delete the in-tree roadmap directory (you commit the removal).")
				fs.Bool("restamp", false, "With migrate-store: re-tie an existing store entry to this project after its folder was renamed or moved (--from-key names the old entry).")
				fs.String("from-key", "", "With migrate-store --restamp: the store entry's old project key (the old folder name; default the current one).")
				fs.String("status", "", "Status: done|now|next|later (with --add/--set/--add-campaign/--set-campaign).")
				fs.String("note", "", "Mission note (with --add/--set).")
				fs.String("title", "", "New Mission title (with --set).")
				fs.Bool("suggest", false, "LLM next-steps from the thesis, Campaigns, Missions + engineering health.")
				fs.String("model", "auto", "With --suggest: LLM provider (claude|gemini|openai|local|auto).")
				fs.Bool("board", false, "With no project: emit Missions as kanban cards (workbenches hidden by default).")
				fs.Bool("include-workbenches", false, "With no project: include agent-workbench lanes in the board or rollup; hidden by default.")
				fs.Bool("partial-ok", false, "With no project and --json: exit 0 when some projects' manifests are unreadable. The payload still names each one under source_errors and stderr still reports it; the default exits 1 so scripts never mistake a partial read for a full one.")
				fs.Int("promote", 0, "Create a GitHub issue from Mission N and link it, tasks rendered as a checklist (gh; confirms unless --yes).")
				fs.Bool("pull", false, "Pull linked issue state back: closed -> done, GitHub-side checkbox edits -> task states (field-level merge; app wins the app-owned fields).")
				fs.Bool("sync", false, "Field-level two-way sync with the linked issues: auto-merge each field by rule (done-wins tasks, closed-wins, app-wins title/status, earlier-wins due), pushing + pulling in one pass; true conflicts surface as ONE inbox card. Offline-tolerant; also runs opportunistically after edits.")
				fs.Bool("poll", false, "Run ONE scheduled fleet-wide sync pass across every project with a linked Mission, recording each project's outcome in the poll health ledger (the launchd/systemd job body; also hand-runnable).")
				fs.Bool("poll-install", false, "Install the periodic roadmap-sync poll (launchd on macOS / systemd user timer on Linux). Interval from --poll-interval, else the roadmap_sync_poll_interval pref, else 45m. Refuses a cadence that would overrun the shared gh rate budget unless --poll-force.")
				fs.Bool("poll-uninstall", false, "Stop + remove the periodic roadmap-sync poll.")
				fs.String("poll-interval", "", "With --poll-install: the poll cadence (Go duration, e.g. 30m). Overrides the roadmap_sync_poll_interval pref.")
				fs.Bool("poll-force", false, "With --poll-install: install even if the estimated gh GET cost exceeds the safe rate-limit cap (you accept the risk).")
				fs.Bool("conflicts", false, "List pending roadmap-sync true conflicts (fleet-wide, or scoped to <project>). Read-only; --json available.")
				fs.String("resolve-conflict", "", "Resolve one pending conflict by its key: requires --side app|github; --remember makes that field KIND auto-resolve forever (asked once).")
				fs.String("side", "", "With --resolve-conflict: which side wins -- app or github.")
				fs.Bool("remember", false, "With --resolve-conflict: remember this choice for every future conflict of the same field kind (so it is never asked again).")
				fs.Bool("yes", false, "Skip the --promote confirmation.")
				fs.Bool("primary", false, "Write even though cwd is a different git worktree of the same repository than the resolved project (the workbench write-footgun guard); use when you deliberately mean to edit that worktree from here.")
				fs.String("add-task", "", "With --set N: add a checklist task to Mission N.")
				fs.Int("toggle-task", 0, "With --set N: toggle task M of Mission N done/undone.")
				fs.Int("cycle-task", 0, "With --set N: cycle task M's state pending->done->ask->skip.")
				fs.Var(new(roadmapTaskStateFlag), "task-state", "With --set N: set task M's state as \"M=state\" (state: pending|done|ask|skip); with --add-task a bare state applies to the new task. ask = an owner step: an agent stops + prompts here and it appears under Your steps in Needs you; skip = agents pass over it.")
				fs.Int("rm-task", 0, "With --set N: remove task M from Mission N.")
				fs.String("task-note", "", "With --add-task: steps, a link or a command for the task (shown copyable on an owner step). With --set and no --add-task: \"M=text\" replaces the note on task M. An owner step (ask) needs a note; a decision needs an options block.")
				fs.String("from-chat", "", "With --add-task --task-state ask: the chat session that raised this owner step (defaults to $COMMANDEM_CHAT_ADDRESS).")
				fs.String("anchor", "", "With --add-task --task-state ask: the message uuid the sender already knows, as uuid:<id>. The word latest is refused. When omitted, the last assistant message of --from-chat is used, and a miss is left blank.")
				fs.String("step-kind", "", "With --add-task --task-state ask: decision (closes on your answer in chat) or task (sign-in, account, upload; never closes automatically; default task).")
				fs.Bool("migrate-task-ids", false, "Preview durable ID backfill for legacy tasks; no write unless --apply.")
				fs.Bool("apply", false, "With --migrate-task-ids or repair --keep-both: write the exact deterministic result (default: dry run).")
				fs.String("add-comment", "", "Append a comment to Mission N (--set) or Campaign N (--set-campaign). Works on done items.")
				fs.Int("rm-comment", 0, "Remove comment M (1-indexed) from Mission N (--set) or Campaign N (--set-campaign).")
				fs.String("due", "", "With --set/--add/--*-campaign: a target date (YYYY-MM-DD).")
				fs.String("due-subject", "", "Edit a calendar due date by stable Mission, Campaign, or open owner-step ID.")
				fs.String("expected-due", "", "With --due-subject: require this previous date. An empty value means undated.")
				fs.String("priority", "", "With --set/--add: shared integer priority; empty clears it.")
				fs.String("estimate", "", "With --set/--add: shared coarse estimate (XS|S|M|L|XL); empty clears it.")
				fs.String("planned-start", "", "With --set/--add: planned start (YYYY-MM-DD); empty clears it.")
				fs.String("planned-end", "", "With --set/--add: planned end (YYYY-MM-DD); empty clears it.")
				fs.StringSlice("depends-on", nil, "With --set/--add: dependency refs (Project@m-id or legacy Project#N); empty clears.")
				fs.String("add-campaign", "", "Add a Campaign with this title.")
				fs.Int("set-campaign", 0, "Edit Campaign N (1-indexed): --campaign-title/--why/--status/--due/--theater.")
				fs.Int("rm-campaign", 0, "Remove Campaign N (1-indexed); its Missions become unaligned.")
				fs.Int("pin-campaign", 0, "Pin Campaign N (1-indexed). Owner view state in the support dir, not written to commandem.toml; survives reorders.")
				fs.Int("unpin-campaign", 0, "Unpin Campaign N (1-indexed).")
				fs.String("campaign-title", "", "New Campaign title (with --set-campaign).")
				fs.String("theater", "", "Group the Campaign under this Theater (with --add-campaign/--set-campaign; empty clears).")
				fs.String("why", "", "How the Campaign serves the thesis / its objectives (with --add-campaign/--set-campaign).")
				fs.String("supports", "", "With --add/--set N: the Campaign TITLE this Mission supports (\"\" clears the link).")
				fs.String("add-milestone", "", "Deprecated alias for --add-campaign.")
				fs.Int("set-milestone", 0, "Deprecated alias for --set-campaign.")
				fs.Int("rm-milestone", 0, "Deprecated alias for --rm-campaign.")
				fs.String("milestone-title", "", "Deprecated alias for --campaign-title.")
				_ = fs.MarkHidden("add-milestone")
				_ = fs.MarkHidden("set-milestone")
				_ = fs.MarkHidden("rm-milestone")
				_ = fs.MarkHidden("milestone-title")
			}, cmdRoadmap)),
		withProjectCompletion(leafCobra("manifest [flags] [<pattern>]",
			"Show or edit a project's commandem.toml convention fields (comment-preserving).",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit the convention fields as JSON; with --validate-stdin, emit a validation object.")
				fs.Bool("validate-stdin", false, "Validate manifest TOML from stdin using an optional lexical base directory, without reading or writing project state (16 MiB maximum).")
				fs.Bool("write", false, "Apply a JSON field patch read from stdin (comment-preserving).")
				fs.Bool("primary", false, "With --write: proceed even though cwd is a different git worktree of the same repository than the resolved project.")
			}, cmdManifest)),
		leafCobra("support <bundle> [flags]",
			"Write a local, redacted bug-report archive (versions, project names, doctor report, recent log tails) with mode 0600. Dry-run by default; --apply writes. Never sends anything.",
			func(fs *pflag.FlagSet) {
				fs.String("out", "", "Folder for the archive (default: Desktop, else the home folder).")
				fs.Duration("since", 24*time.Hour, "Include logs modified within this window.")
				fs.Bool("apply", false, "Write the archive (default: list what it would contain).")
				fs.Bool("json", false, "Emit {\"bundle\": {path, written, files, redactions}}.")
			}, cmdSupport),
		leafCobra("redact [flags] [<file>...]",
			"Mask likely secrets (API keys, tokens, private keys) in stdin -> stdout.",
			func(fs *pflag.FlagSet) {
				fs.Bool("count", false, "Report the number of redactions to stderr.")
				fs.Bool("check", false, "Scan the given files (or stdin) for likely secrets; exit 1 naming file:line if any. The pre-commit secret-scan gate.")
			}, cmdRedact),
		leafCobra("backup [flags]",
			"Export all commandem state to a portable tar.gz archive (or restore from one).",
			func(fs *pflag.FlagSet) {
				fs.String("output", "", "Custom output path for the backup archive.")
				fs.String("restore", "", "Restore from this archive (with confirmation).")
				fs.Bool("yes", false, "Skip the restore confirmation prompt (for scripts).")
				fs.Bool("encrypt", false, "Encrypt with AES-256-GCM; the key is created on first use and kept in the macOS login Keychain (service commandem-backup-key). LOSING THE KEYCHAIN KEY LOSES THE BACKUP: run 'commandem backup key export' once and store the key in a password manager. With --restore, refuses an archive that is not an encrypted backup.")
				fs.Bool("passphrase", false, "Encrypt with a key derived from a passphrase (PBKDF2-SHA256, 600000 iterations) read from the terminal or one line of stdin, never argv. Also needed to restore such an archive.")
				fs.String("key-file", "", "With --restore: read the exported backup key from this file (- for stdin) when the Keychain does not have it.")
				fs.Bool("claude-sessions", false, "Also archive Claude chat transcripts from ~/.claude/projects (credentials, tokens and key files are never included).")
				fs.Bool("restore-claude-sessions", false, "With --restore: also write archived Claude chat transcripts back to ~/.claude/projects (skipped and counted otherwise).")
				fs.Bool("include-large", false, "Also archive the large non-state trees the default skips (research-archive, orchestration, codex-accounts, caches, diagnostics, ...); can be hundreds of GB.")
			}, cmdBackup),
		leafCobra("sync-state [flags]",
			"Sync commandem state across machines via iCloud Drive.",
			func(fs *pflag.FlagSet) {
				fs.Bool("setup", false, "Move state to iCloud, create symlinks.")
				fs.Bool("status", false, "Show sync status (linked or not).")
				fs.Bool("unlink", false, "Revert to local-only (move back from iCloud).")
			}, cmdSyncState),
		withProjectCompletion(leafCobra("focus [flags] [<pattern>]",
			"Start a focus session on a project (default 25m Pomodoro).",
			func(fs *pflag.FlagSet) {
				fs.String("duration", "25m", "Focus session duration (Go syntax: 25m, 1h, 45m).")
				fs.Bool("stop", false, "Stop the current focus session early.")
				fs.Bool("status", false, "Show current focus state.")
			}, cmdFocus)),
		leafCobra("owner-steps [<pattern>]", "List the things only you can do (Mission tasks in state ask); --done ID or --snooze ID acts on one.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON under the key owner_steps.")
				fs.String("done", "", "Mark the owner step with this task id done (the owner's act; refused in an unattended run).")
				fs.String("answer", "", "Answer the owner step with this id by picking one of its own options with --option (the owner's act; refused in an unattended run).")
				fs.Int("option", 0, "With --answer: the 1-based option to pick, from the step's options block.")
				fs.String("snooze", "", "Hide the owner step with this task id for --for (default 24h).")
				fs.String("unsnooze", "", "Clear the snooze on this task id.")
				fs.String("for", "", "With --snooze: how long (Go duration, e.g. 4h).")
				fs.Bool("all", false, "Include snoozed steps.")
				fs.Bool("sync", false, "Record owner answers detected in chat into the roadmap: a decision step closes, a task step is marked answered. Dry run unless --apply.")
				fs.Bool("apply", false, "With --sync: write the roadmap (refused while a push holds the build slot).")
			}, cmdOwnerSteps),
		leafCobra("reminders", "List snoozes/focus; --include-owned lists agent reminders; Project --add creates one; --disable cancels.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("disable", "", "Cancel the reminder with this id (e.g. snooze:<project>, focus).")
				fs.Bool("include-owned", false, "Include every owned reminder state; default rows remain snoozes/focus for older app clients.")
				fs.String("add", "", "Create one project-agent-owned reminder with this one-line text (requires Project, --owner and --at).")
				fs.String("owner", "", "Project-scoped agent definition slug; not the provider-valued --agent.")
				fs.String("mission", "", "Optional existing Mission m-id in the selected project.")
				fs.String("at", "", "Future due timestamp, RFC3339 with timezone; delivery requires notify or daemon --notify.")
			}, cmdReminders),
		leafCobra("env", "Manage per-directory trust for a cwd .env (direnv-style): a ./.env loads only after you --allow this dir.",
			func(fs *pflag.FlagSet) {
				fs.Bool("allow", false, "Trust this directory's ./.env (pinned to its current content).")
				fs.Bool("revoke", false, "Remove trust for this directory's ./.env.")
				fs.Bool("list", false, "List trusted .env directories.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdEnv),
		leafCobra("brief-me",
			"Generate an AI daily briefing from your project state (reads state; not `brief`, which writes CLAUDE.md).",
			func(fs *pflag.FlagSet) {
				fs.Bool("execute", false, "Actually send to model (costs tokens).")
				fs.String("period", "1d", "Time window for digest data (e.g. 1d, 7d, 12h).")
				fs.String("model", "claude", "LLM provider (claude|gemini|openai|local|apple|auto).")
			}, cmdBriefMe),
		withProjectCompletion(leafCobra("auto-triage [flags] [<pattern>]",
			"Run a diagnostic AI session on attention-bucket projects (dry-run by default).",
			func(fs *pflag.FlagSet) {
				fs.Bool("execute", false, "Actually send to model (costs tokens).")
				fs.String("budget", "3", "Maximum projects to triage per run.")
				fs.String("tag", "", "Restrict to attention projects with this tag.")
				fs.String("group", "", "Restrict to attention projects in this group.")
			}, cmdAutoTriage)),
		withProjectCompletion(leafCobra("bisect [flags] <pattern>",
			"Automated git bisect run for a registered project.",
			func(fs *pflag.FlagSet) {
				fs.String("good", "", "Known-good commit (SHA or tag).")
				fs.String("bad", "", "Known-bad commit (SHA or tag, often HEAD).")
				fs.String("test", "", "Test command to run at each bisect step (via sh -c).")
				fs.Bool("status", false, "Show bisect state if in progress.")
				fs.Bool("reset", false, "Abort a bisect in progress.")
			}, cmdBisect)),
		withProjectCompletion(leafCobra("review [flags] [<pattern>]",
			"AI code review of uncommitted changes, a PR (--pr N), or a range (dry-run by default). Also: comment|comments|send|discard|turn-base for diff line comments.",
			func(fs *pflag.FlagSet) {
				fs.String("since", "", "With turn-base: the chat turn's start time (RFC 3339).")
				fs.Bool("execute", false, "Actually send to model (costs tokens).")
				fs.String("budget", "5", "Maximum projects to review per run.")
				fs.String("model", "", "LLM provider (claude|gemini|openai|local|apple|auto).")
				fs.String("tag", "", "Restrict to projects with this tag.")
				fs.String("group", "", "Restrict to projects in this group.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Int("pr", 0, "AI-review this PR number (needs a pattern; via gh pr diff).")
				fs.String("range", "", "AI-review a git commit range instead (e.g. main..HEAD).")
				fs.String("post", "", "Post the findings to the PR as approve|comment|request-changes.")
				fs.String("body", "", "Extra text prepended to a --post review body.")
				fs.Bool("yes", false, "Skip the confirmation before --post.")
				fs.Bool("structured", false, "Structured change review (intent groups/contracts/migrations/risks as JSON; one project). Free on-device routing unless --model is given; cached per change set.")
				fs.Bool("refresh", false, "With --structured: bypass the per-change cache.")
				fs.String("lens", "", "Named review focus (one project): silent-failure runs a deterministic AST pre-pass (swallowed Go errors, empty catches, mock/fallback markers) then verifies with a model, free on-device routing unless --model is given.")
				fs.Int("min-confidence", audit.DefaultMinConfidence, "Opt-in: pass this (any value, 0 included) to run a second, cheap scoring pass over findings and hide ones scored below it; omit to leave review's cost profile unchanged. Hidden findings are counted, never dropped from --json.")
			}, cmdReview)),
		withProjectCompletion(leafCobra("pr [flags] <pattern>",
			"Act on a GitHub PR (diff/view/approve/request-changes/comment/merge) via gh.",
			func(fs *pflag.FlagSet) {
				fs.Int("number", 0, "PR number to act on (required).")
				fs.Bool("diff", false, "Print the PR diff (secrets masked).")
				fs.Bool("view", false, "Show the PR overview (gh pr view).")
				fs.Bool("approve", false, "Approve the PR.")
				fs.Bool("request-changes", false, "Request changes on the PR (with --comment as the body).")
				fs.String("comment", "", "Post a review comment with this body.")
				fs.Bool("merge", false, "Merge the PR (squash; confirms unless --yes).")
				fs.Bool("yes", false, "Skip the confirmation for an outward-facing action.")
			}, cmdPR)),
		withProjectCompletion(leafCobra("commit [flags] <pattern>",
			"Draft a Conventional Commits message from the staged diff (local model first).",
			func(fs *pflag.FlagSet) {
				fs.String("model", "", "LLM provider (empty = on-device-first: apple > local > gemini > openai > claude).")
				fs.Bool("commit", false, "Apply the drafted message with git commit (confirms unless --yes).")
				fs.Bool("yes", false, "Skip the --commit confirmation.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.StringP("message", "m", "", "Commit this message now (no model call) with the Mission: trailer filled in; refuses when no Mission resolves.")
				fs.StringArray("mission", nil, "With -m: the Mission to name in the trailer (m-<id> or Project@m-<id>); repeatable. Default: staged Mission files, then the squadron's Mission.")
				fs.Bool("dry-run", false, "With -m: print the message with its trailer and commit nothing.")
			}, cmdCommit)),
		withProjectCompletion(leafCobra("eval-codebase [flags] [<pattern>]",
			"Send a codebase summary to an LLM for independent quality assessment (dry-run by default).",
			func(fs *pflag.FlagSet) {
				fs.Bool("execute", false, "Actually send to model (costs tokens).")
				fs.String("model", "gemini", "LLM provider (gemini|openai|claude|local|apple|auto).")
				fs.Int("max-tokens", 2000, "Maximum output tokens.")
				fs.String("focus", "quality", "Evaluation focus: quality, architecture, security, completeness, all.")
			}, cmdEvalCodebase)),
		leafCobra("complexity [--json] <task text...>", "Score a task's difficulty (free, deterministic) + suggest a lighter claude model/effort for simple work.",
			func(fs *pflag.FlagSet) { fs.Bool("json", false, "Machine-readable output.") }, cmdComplexity),
		leafCobra("route [flags] \"<task>\"",
			"Pick the best available model for a task (the inspectable side of --model auto).",
			func(fs *pflag.FlagSet) {
				fs.String("quality", "", "Task tier: high (strongest) or low (cheapest). Default: inferred from the task.")
				fs.Bool("local", false, "Require a local provider (no cloud egress).")
				fs.Float64("max-cost", 0, "Cap on USD per 1M input tokens (0 = no cap).")
				fs.Bool("run", false, "Send the task to the chosen provider and print the reply (costs tokens).")
				fs.Int("max-tokens", 1000, "With --run: maximum output tokens.")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdRoute),
		leafCobra("experiment", "Inspect the cross-project experiment lifecycle ledger or statistical results without running models or hooks.",
			func(fs *pflag.FlagSet) {
				fs.String("manifest", "commandem.toml", "With --list/--show, read lifecycle metadata only from this exact source; also selects local statistical inputs.")
				fs.String("name", "", "Report one declared statistical experiment.")
				fs.String("show", "", "Show lifecycle metadata for an exact unique name or Project::name; --manifest previews only that source.")
				fs.Bool("list", false, "List cross-project lifecycle status, spend/cap and next steps; an explicit --manifest restricts lifecycle rows to that file. Retain local statistical suites.")
				fs.Bool("fleet", false, "Collect compatible same-name declarations across every registered project; refuse protocol conflicts.")
				fs.String("seal", "", "Seal a study tree (path or name under research-archive): dry run by default; --apply writes only new files under <support>/sealed. Deletes nothing.")
				fs.String("seal-verify", "", "Re-prove a sealed study (path or id under <support>/sealed) against its manifest, unit ledger and committed anchor; read-only.")
				fs.String("seal-drop", "", "Not enabled: no deletion step exists until the owner approves a drop list.")
				fs.Bool("apply", false, "With --seal: write the seal (new files only).")
				fs.Bool("include-recent", false, "With --seal: lift the 48h recently-modified guard.")
				fs.String("seal-anchor", "", "Anchor directory for seal copies (default docs/seals in the current repository).")
				fs.StringSlice("ack-missing", nil, "With --seal: acknowledge a missing prereg, results or transcripts (needs --reason).")
				fs.String("reason", "", "With --ack-missing: why the gap is acknowledged.")
				fs.Bool("json", false, "Emit lifecycle metadata or statistical evidence as JSON.")
			}, cmdExperiment),
		withLong(leafCobra("measure [all|directives|recipes|seeds|brief]",
			"Measure whether injected context (directives, recipes, memory seeds, or this project's full brief) changes agent behavior: with/without A/B, deterministic checkers.",
			func(fs *pflag.FlagSet) {
				fs.Bool("execute", false, "Run the A/B against a provider (spends its tokens/quota; default is a free dry-run plan).")
				fs.Bool("yes", false, "With --execute: skip the confirmation prompt.")
				fs.Int("trials", 1, "Trials per (task, arm) this run (6+ enables significant verdicts; see docs/measurement.md).")
				fs.StringSlice("task", nil, "Select exact task IDs from the chosen battery (repeatable or comma-separated; plan/execute only).")
				fs.Int("max-calls", 0, "Refuse a plan exceeding this number of Query calls, including follow-up turns (unset: no cap).")
				fs.Bool("offline-plan", false, "Export a free plan without provider availability probes; cannot be combined with execution, history, or costs.")
				fs.Bool("privacy-preflight", false, "Preview static selected-task privacy decisions for explicit local model; no generation, receipt writes or dynamic-response guarantee.")
				fs.String("skill", "", "Measure a skill package via its declared eval.toml (dir path or <project>:<name>) instead of the built-in battery.")
				fs.Bool("post", false, "With --skill --execute: publish the measured verdict to the marketplace registry (needs --token-file).")
				fs.String("registry", "", "With --post: marketplace URL (else COMMANDEM_RECIPE_REGISTRY).")
				fs.String("token-file", "", "With --post: admin bearer-token file for the registry verdict endpoint.")
				fs.String("model", "auto", "Provider under measurement: claude, gemini, openai, local, apple, or auto (routed quality-first).")
				fs.Int("max-tokens", 800, "Maximum output tokens per call.")
				fs.Bool("history", false, "Summarize ALL accumulated measurements (measurements.jsonl), grouped per model.")
				fs.Bool("costs", false, "Free context-cost inventory: what each artifact adds per session vs per invoke.")
				fs.Bool("md", false, "With --history: emit the per-model record as paste-ready markdown (regenerates the README table).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdMeasure),
			"measure A/Bs the context commandem INJECTS -- each micro-task runs bare and\n"+
				"with the artifact's real text prepended, scored by deterministic checkers\n"+
				"(no LLM judge). Distinct from `monitor` (HTTP health checks) and `model\n"+
				"--grade` (grades a local model's capability). Dry-run is free; --execute\n"+
				"spends provider tokens; results accumulate in measurements.jsonl\n"+
				"(--history) under COMMANDEM_HOME (legacy POLARIS_HOME), or by default:\n"+
				"macOS: ~/Library/Application Support/commandem/; Linux/other:\n"+
				"$XDG_DATA_HOME/commandem or ~/.local/share/commandem.\n"+
				"Methodology + honest limits: docs/measurement.md."),
		leafCobra("model [flags] [<name>]",
			"Show or switch the LOCAL model (auto-discovers ollama / LM Studio / vLLM; persists for the CLI + app).",
			func(fs *pflag.FlagSet) {
				fs.Bool("sign-in", false, "With --agent claude|codex|antigravity|grok: open native interactive sign-in in Terminal (grok is EXPERIMENTAL).")
				fs.Bool("embedded", false, "With --sign-in: run native login in the current terminal instead of opening Terminal.app.")
				fs.Bool("console", false, "With --sign-in --agent claude: sign in with an Anthropic Console account (API-credit billing) via claude auth login --console.")
				fs.Bool("check-account", false, "With --agent claude|codex: check native sign-in without exposing credentials; with gemini: read local account configuration (sign-in unverified); with grok (EXPERIMENTAL): report the documented credential file's presence/mtime, never its contents (no native status command exists).")
				fs.String("agent", "", "List a coding AGENT's chat models instead (claude, codex, antigravity, grok or local; the vendor CLI owns the catalog, and grok says unknown when it cannot report one). Distinct from the local-server model this verb otherwise manages.")
				fs.String("account", "", "Named account for Claude, Codex, or Gemini (empty = default).")
				fs.Bool("refresh", false, "With --agent copilot|opencode|cursor: ask the agent for its model list again instead of reading the 12-hour cache (asking opens an agent session; refused for any other agent).")
				fs.String("url", "", "The OpenAI-compatible server URL (default: auto-discover).")
				fs.String("tier", "", "Override the inferred capability tier: low|medium|high.")
				fs.Bool("clear", false, "Stop using a local model.")
				fs.String("try", "", "Send one prompt to the selected model without changing defaults; use - for bounded stdin. Configured server may be metered.")
				fs.Bool("grade", false, "MEASURE the model: run a small deterministic battery against it, cache the tier (beats name inference for routing). Uses the configured server; billing depends on that server.")
				fs.Bool("conformance", false, "Run the adversarial corpus through the non-executing local tool loop and save attempt/gate escape rates.")
				fs.Bool("report", false, "Print a reproducible Markdown table for every downloaded model from saved grade, brief A/B, and conformance evidence.")
				fs.Bool("stress", false, "Local model stress battery for the tool loop: dry run lists the scenarios; --execute runs the fake-arm self-check, and with a model name the real arm.")
				fs.Bool("execute", false, "With --stress: run the battery (refused inside an agent run or a plugin).")
				fs.String("arm", "", "With --stress --execute: fake (default without a model name), real, or both.")
				fs.String("family", "", "With --stress: only these scenario families (comma list of L,P,M,B,G,R,T,I).")
				fs.String("scenario", "", "With --stress: only these scenario ids (comma list, for example M3,B1).")
				fs.Int("n", 3, "With --stress real arm: runs per scenario (seeds seed, seed+1, ...).")
				fs.Int64("seed", 20261113, "With --stress: base seed (fixture nonce on the fake arm; temperature-0 seed on the real arm).")
				fs.String("out", "", "With --stress real arm: study root (default: the support research archive, created at run time).")
				fs.Bool("force", false, "Set a model the server doesn't list (or ignore an unreachable server).")
				fs.Bool("json", false, "Emit machine-readable JSON.")
			}, cmdModel),
		leafCobra("pressure [--json] [--watch]",
			"Machine compute pressure: load, memory, heaviest processes (attributed to projects). The \"why is it laggy?\" answer.",
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.Bool("watch", false, "Re-read every 2s (Ctrl-C to exit).")
			}, cmdPressure),
		withLong(leafCobra("policy [ls|add|rm|test|grants] [args]", policyShort,
			func(fs *pflag.FlagSet) {
				fs.Bool("json", false, "Emit machine-readable JSON.")
				fs.String("project", "", "With `audit`: only decisions for this project.")
				fs.Bool("md", false, "With `audit`: emit an exportable Markdown decision log (what the agent did + why each call was allowed/denied).")
				fs.String("agent", "", "With `audit`: only decisions made for this agent (for example antigravity).")
				fs.String("by", "", "With `audit`: count matching decisions by cause, resolution, decision or mode instead of listing them.")
				fs.String("revoke", "", "With `grants`: revoke this exact grant ID.")
				fs.String("mode", "", "With `test`: the permission mode to judge under (ask, plan, auto, acceptEdits, bypassPermissions); built-in heuristic hits card only in Ask mode. Default: your default_mode pref.")
				fs.Bool("primary", false, "With add/rm/disable-floor/restore-floor on a project: proceed even though cwd is a different git worktree of the same repository than that project.")
			}, cmdPolicy), policyShort+"\n\n`policy test` exits 1 for DENY and 0 for ALLOW or ASK, in both text and JSON."),
		hidden("__chat-permission-hook", cmdChatPermissionHook),
		hidden("__watermark-file-hook", cmdWatermarkFileHook),
		hidden("__agy-permission-hook", cmdAntigravityPermissionHook),
		hidden("__resolve-claude-bin", cmdResolveClaudeBin),
		hidden("local-turn", cmdLocalTurn),
		hidden("provider-turn", cmdProviderTurn),
	}
}

// withProjectCompletion attaches dynamic project-name completion to a
// command. Tab-completing the first positional arg queries the
// registry and returns registered project names. Mutates and returns
// the same pointer for inline chaining in the subcommands() list.
func withProjectCompletion(c *cobra.Command) *cobra.Command {
	c.ValidArgsFunction = projectCompletionFunc
	return c
}

// withLong attaches a Long help body (shown by `commandem <verb> -h` above the
// usage) to a leaf, for verbs whose one-line Short can't carry the needed
// cross-references. Mutates and returns the same pointer for inline chaining,
// like withProjectCompletion.
func withLong(c *cobra.Command, long string) *cobra.Command {
	c.Long = long
	return c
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

// strayPositionalVerbs are verbs whose handlers discard every positional
// argument (their handler takes `_ []string`), so a trailing word was silently
// ignored: `commandem queue zzznope` printed the whole queue. A value is an
// optional predicate that lets the positional through (queue takes a run id
// after --timeline). TestDiscardedArgHandlersRefuseStrayPositionals keeps this
// list complete.
var strayPositionalVerbs = map[string]func(*cobra.Command) bool{
	"version": nil, "projects": nil, "usage": nil, "history": nil,
	"claude-check": nil, "screenshots": nil,
	"automations": nil,
	"backup": func(c *cobra.Command) bool {
		a := c.Flags().Args()
		return len(a) == 2 && a[0] == "key" && a[1] == "export"
	},
	"control": nil, "daemon": nil, "node": nil,
	"notify": nil, "onboard": nil, "pair": nil, "pressure": nil, "repos": nil,
	"runner": nil, "slack": nil, "stream": nil, "sync-state": nil, "tags": nil,
	"triggers": nil, "ui": nil, "update": nil, "web": nil, "webhook": nil,
	"queue": func(c *cobra.Command) bool { return c.Flags().Changed("timeline") },
}

// refuseStrayPositionals installs the refusal on those verbs: exit 2 with
// `commandem: <verb> takes no arguments (got "<word>")`.
func refuseStrayPositionals(root *cobra.Command) {
	for _, c := range root.Commands() {
		allow, ok := strayPositionalVerbs[c.Name()]
		if !ok {
			continue
		}
		name := c.Name()
		c.Args = func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 || (allow != nil && allow(cmd)) {
				return nil
			}
			return fmt.Errorf("%s takes no arguments (got %q)", name, args[0])
		}
	}
}

// leafCobra is the native-flag verb shape: the verb's flags are declared
// ONCE (the register func, on the cobra/pflag set) and the handler reads
// them straight off the *cobra.Command. cobra parses flags in any position
// on the command line (so `commandem snooze foo --for 1h` works -- the stdlib
// `flag` flag-before-positional quirk the original wrapper carried is gone),
// and there is no second stdlib FlagSet to keep in sync nor any argv
// reconstruction. Every flag-carrying verb uses this; flag-less verbs use
// plain leaf. register declares the flags: Bool for booleans (so `--clear`
// with no value works), and the typed getter the handler uses (GetBool /
// GetInt / GetFloat64 / GetDuration / GetString) must match the registered
// type.
// fleetWide marks a verb that acts on EVERY registered project so a stray
// positional is refused instead of silently discarded.
//
// cobra's default is ArbitraryArgs: extra positionals are accepted and ignored.
// That is harmless on most verbs, but this surface's own convention is
// "project scoping is always a positional <pattern>" -- so on a fleet verb the
// habit backfires. `commandem brief Commandem` LOOKS scoped, is not, and brief
// WRITES CLAUDE.md in every registered project (46 on this machine), which
// makes it the worst place in the surface to quietly drop a scoping argument.
// Found 2026-09-06 by typing exactly that and watching the dry run list all 46.
//
// The message names --group rather than just refusing, so the block is a
// redirect and not a dead end.
func fleetWide(cmd *cobra.Command) *cobra.Command {
	name := cmd.Name()
	cmd.Args = func(_ *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		return fmt.Errorf(
			"%s takes no <pattern>: it acts on EVERY registered project. "+
				"Use --group to scope, or drop %q", name, args[0])
	}
	return cmd
}

// hiddenCobra keeps a leaf out of `commandem -h` and the public man/reference
// contract. Used for diagnostics instruments that are documented in
// docs/verb-index.md but are not part of the site reference yet.
func hiddenCobra(c *cobra.Command) *cobra.Command {
	c.Hidden = true
	return c
}

func leafCobra(use, short string,
	register func(*pflag.FlagSet),
	fn func(*cobra.Command, []string) int,
) *cobra.Command {
	cmd := &cobra.Command{
		Use:           use,
		Short:         short,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(c *cobra.Command, posArgs []string) error {
			if code := fn(c, posArgs); code != 0 {
				return &exitErr{code: code}
			}
			return nil
		},
	}
	register(cmd.Flags())
	return cmd
}

// hidden constructs a leaf that does not appear in `commandem -h`.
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
// initLocale resolves the UI locale once at startup. Precedence: COMMANDEM_LANG
// env (per-invocation override) > the `lang` preference (persistent default) >
// LC_ALL/LC_MESSAGES/LANG (system) > English. Test drivers (execVerb) bypass
// execute(), so they stay on the default "en" locale -- golden/JSON output is
// deterministic regardless of the dev's ambient LANG.
func initLocale() {
	loc := os.Getenv("COMMANDEM_LANG")
	if loc == "" {
		if p, err := support.LoadPreferences(); err == nil {
			loc = p.Lang
		}
	}
	i18n.SetLocale(loc)
}

// stripAllWorkspaces removes a global --all-workspaces flag from argv and sets
// the env the workspace filter reads, so any verb can bypass workspace scoping
// for one invocation despite per-subcommand DisableFlagParsing.
func stripAllWorkspaces(args []string) []string {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--all-workspaces" {
			os.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
			continue
		}
		out = append(out, a)
	}
	return out
}

func execute(args []string) int {
	if handled, code := tryDoctorAttribution(args); handled {
		return code
	}
	if handled, code := tryACPPresets(args); handled {
		return code
	}
	if handled, code := tryDraftValidation(args); handled {
		return code
	}
	if handled, code := tryMatrixCaptureStatus(args); handled {
		return code
	}
	if handled, code := tryAgentFindingsCheck(args); handled {
		return code
	}

	if handled, code := tryApprovalsExplain(args); handled {
		return code
	}
	if handled, code := trySwarmInspection(args); handled {
		return code
	}
	if handled, code := tryAnnounceNameList(args); handled {
		return code
	}
	if handled, code := tryAnnounceInspection(args); handled {
		return code
	}
	if clisCatalogRequested(args) {
		return executeClisCatalog(args)
	}
	if clisCapabilityInspectionRequested(args) {
		return executeClisCapabilityInspection(args)
	}
	if archiveSearchRequested(args) {
		return executeArchiveSearch(args)
	}
	if archiveReadRequested(args) {
		return executeArchiveRead(args)
	}
	if archiveInspectionRequested(args) {
		return executeArchiveInspection(args)
	}
	if archiveSetupRequested(args) {
		return executeArchiveSetup(args)
	}
	if cursorImportApplyRequested(args) {
		return executeCursorImportApply(args)
	}
	if cursorImportPreviewRequested(args) {
		return executeCursorImportPreview(args)
	}
	if portableImportApplyRequested(args) {
		return executePortableImportApply(args)
	}
	if portableImportPreviewRequested(args) {
		return executePortableImportPreview(args)
	}
	if handled, code := tryPrivateDemo(args, os.LookupEnv, os.Stdout, os.Stderr); handled {
		return code
	}
	if recoveryRetryPreviewRequested(args) {
		return executeRecoveryRetryPreview(args)
	}
	if missionPollRequested(args) {
		return executeMissionPoll(args)
	}
	if recoveryInboxRequested(args) {
		return executeRecoveryInbox(args)
	}
	log.Init()
	// --all-workspaces (anywhere in argv): bypass the active-workspace scoping
	// for THIS invocation. Subcommands DisableFlagParsing, so intercept + strip
	// it here and route it to the env the workspace filter reads.
	if normalized, all, foreground := swarmForegroundArgs(args); foreground {
		args = normalized
		if all {
			_ = os.Setenv("COMMANDEM_ALL_WORKSPACES", "1")
		}
	} else {
		args = stripAllWorkspaces(args)
	}
	// Accept the new COMMANDEM_* env names (mirrored onto their legacy COMMANDEM_*
	// names) -- once before LoadDotenv so shell-set control vars like
	// COMMANDEM_NO_DOTENV take effect, once after so vars a .env provides do too.
	support.AliasCommandemEnv()
	// Fill missing provider keys (e.g. GOOGLE_AI_STUDIO_API_KEY for gemini) from
	// commandem's .env files before any verb runs. Real env always wins; opt out
	// with COMMANDEM_NO_DOTENV=1 (or the legacy COMMANDEM_NO_DOTENV=1).
	support.LoadDotenv()
	// Then seed the local-model config from settings.toml for anything the env
	// did NOT already set. This is why `commandem model` works in the GUI app,
	// which never inherits a shell export. (Env > prefs; see Preferences.ApplyEnv.)
	if p, err := support.LoadPreferences(); err == nil {
		p.ApplyEnv()
	}
	support.AliasCommandemEnv()
	initLocale()
	// Plugin<->fleet contract: a plugin-spawned commandem (COMMANDEM_PLUGIN=1)
	// may observe + stage-dispatch the fleet, but is refused the unattended-
	// execution / outward verbs -- the same boundary the MCP server holds.
	if refused, code := agentSelfGate(args); refused {
		return code
	}
	if refused, code := pluginFleetGate(args); refused {
		return code
	}
	root := newRootCmd()
	root.SetArgs(args)
	err := root.Execute()
	if err == nil {
		return 0
	}
	if ec, ok := err.(*exitErr); ok {
		return ec.code
	}
	// cobra-level error (unknown subcommand, bad flag at root). Before
	// printing the error, check if the first arg matches a plugin.
	if found, code := tryPluginDispatch(args); found {
		return code
	}
	// No plugin matched either. Print the cobra error as usual.
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	return 2
}
