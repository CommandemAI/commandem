package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/claudebin"
)

// cmdAccount wraps the `claude auth` flow so the desktop shell can
// manage the Claude (CLI) identity that chat/ask/approve run as.
// commandem only DISPATCHES the official commands — it never reads,
// stores, or moves the token (claude owns its own auth; doctrine:
// the Go core stays credential-free).
//
//	commandem account            # claude auth status
//	commandem account status     # claude auth status
//	commandem account logout     # claude auth logout
//	commandem account login      # opens Terminal: claude auth login
func cmdAccount(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "status", "":
		return claudeAuth("status", asJSON)
	case "logout":
		return claudeAuth("logout", false)
	case "login":
		// Interactive (browser / prompts) — needs a real TTY.
		return actions.ClaudeAuthLogin()
	default:
		fmt.Fprintln(os.Stderr,
			"commandem: usage: commandem account [--json] [status|login|logout]")
		return 2
	}
}

// claudeAuth runs a non-interactive `claude auth <verb>` and passes
// claude's own output straight through (status/logout are safe to
// capture; login is not — that's handled separately).
func claudeAuth(verb string, jsonOut bool) int {
	claudeBin := claudebin.Path()
	if claudeBin == "" {
		if jsonOut {
			printJSON(map[string]any{"logged_in": false, "detail": claudebin.NotFoundMsg})
			return 1
		}
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg)
		return 1
	}
	cmd := exec.Command(claudeBin, "auth", verb)
	cmd.Env = claudebin.EnsurePATH(os.Environ())
	out, err := cmd.CombinedOutput()
	if jsonOut && verb == "status" {
		// claude's auth-status output has no stable machine format, so
		// surface the script-relevant boolean (exit 0 == logged in) plus
		// the raw detail rather than parse it.
		printJSON(map[string]any{"logged_in": err == nil, "detail": strings.TrimSpace(string(out))})
		if err != nil {
			return 1
		}
		return 0
	}
	os.Stdout.Write(out)
	if err != nil {
		return 1
	}
	if verb == "logout" {
		fmt.Println("commandem: logged out. `commandem account login` to sign in" +
			" (a different account switches who chat/ask/approve run as).")
	}
	return 0
}
