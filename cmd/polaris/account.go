package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/example-org/private-repo/internal/actions"
	"github.com/example-org/private-repo/internal/claudebin"
)

// cmdAccount wraps the `claude auth` flow so the desktop shell can
// manage the Claude (CLI) identity that chat/ask/approve run as.
// polaris only DISPATCHES the official commands — it never reads,
// stores, or moves the token (claude owns its own auth; doctrine:
// the Go core stays credential-free).
//
//	polaris account            # claude auth status
//	polaris account status     # claude auth status
//	polaris account logout     # claude auth logout
//	polaris account login      # opens Terminal: claude auth login
func cmdAccount(args []string) int {
	fs := flag.NewFlagSet("account", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "Emit machine-readable JSON (status only).")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	sub := "status"
	if fs.NArg() > 0 {
		sub = fs.Arg(0)
	}
	switch sub {
	case "status", "":
		return claudeAuth("status", *asJSON)
	case "logout":
		return claudeAuth("logout", false)
	case "login":
		// Interactive (browser / prompts) — needs a real TTY.
		return actions.ClaudeAuthLogin()
	default:
		fmt.Fprintln(os.Stderr,
			"polaris: usage: polaris account [--json] [status|login|logout]")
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
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg)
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
		fmt.Println("polaris: logged out. `polaris account login` to sign in" +
			" (a different account switches who chat/ask/approve run as).")
	}
	return 0
}
