package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/example-org/private-repo/internal/agents"
)

// cmdChat is the thin CLI wrapper around agents.Chat — the live,
// bidirectional `claude` proxy backing the desktop window's Chat pane.
// It owns NO chat logic (that all lives in internal/agents, behind the
// same safety floor as `ask`/`approve`); it just resolves the project,
// wires stdin/stdout, and translates signals into a clean shutdown.
//
// Protocol: reads polaris user-turn lines ({"text":"..."}) on stdin,
// emits ChatEvent NDJSON on stdout (hello -> session -> delta/message/
// tool/result, error on failure). Schema-versioned in the hello event,
// the same discipline as `polaris stream`.
func cmdChat(args []string) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(),
			"Usage: polaris chat [--mode M] [--resume SESSION_ID] <pattern>")
		fmt.Fprintln(fs.Output(),
			"  Live bidirectional Claude proxy for the matched project.")
		fmt.Fprintln(fs.Output(),
			"  stdin:  {\"text\":\"...\"} lines (one user turn per line)")
		fmt.Fprintln(fs.Output(),
			"  stdout: ChatEvent NDJSON (hello|session|delta|message|tool|result|error)")
		fmt.Fprintln(fs.Output(),
			"  --resume continues a prior Claude session (from `polaris sessions`).")
		fs.PrintDefaults()
	}
	fs.String("mode", "default",
		"claude permission mode (plan|acceptEdits|dontAsk|bypassPermissions|default)")
	resume := fs.String("resume", "", "resume a prior Claude session id")
	model := fs.String("model", "", "claude model (e.g. sonnet, opus, haiku, claude-fable-5, or a full id; empty = claude default)")
	effort := fs.String("effort", "", "claude effort level (low|medium|high; empty = default)")
	approve := fs.Bool("approve", false,
		"interactive per-tool Allow/Deny prompts (default mode only; the caller must render `confirm` events)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	// Three-tier: explicit --mode > preference > hardcoded "default".
	mode := resolveMode(fs, "default")
	if !agents.ValidModes[mode] {
		fmt.Fprintf(os.Stderr,
			"polaris: invalid --mode %q (plan|acceptEdits|dontAsk|bypassPermissions|default).\n",
			mode)
		return 2
	}
	rest := fs.Args()
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "polaris: usage: polaris chat [--mode M] [--resume ID] <pattern>")
		return 2
	}
	cfg, code := resolveConfig(rest[0])
	if cfg == nil {
		return code
	}

	// Ctrl-C / SIGTERM (the window quitting closes our stdin, which
	// also ends the session) cancels the context so claude is torn
	// down and the single-flight quota lock is released promptly.
	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	err := agents.Chat(ctx, agents.ChatOpts{
		Project:    cfg.Name,
		WorkingDir: cfg.WorkingDir,
		Mode:       mode,
		ResumeID:   *resume,
		Model:      *model,
		Effort:     *effort,
		// Either the flag (explicit CLI use) or the env var. The
		// desktop client uses the ENV var deliberately: an older
		// polaris binary errors on an unknown --flag (Go's flag pkg
		// doesn't ignore it) but silently ignores an unknown env var,
		// so new-app/old-binary skew degrades to prior behavior
		// instead of breaking chat entirely.
		InteractiveApproval: *approve || os.Getenv("POLARIS_CHAT_APPROVE") == "1",
		MemLimitMB:          resolveMemLimit(cfg),
	}, os.Stdin, os.Stdout)
	if err != nil && ctx.Err() == nil {
		// The error was already emitted as an `error` ChatEvent on
		// stdout for the window; stderr is for a human running it raw.
		fmt.Fprintf(os.Stderr, "polaris: chat: %v\n", err)
		return 1
	}
	return 0
}
