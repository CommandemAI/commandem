package main

import (
	"fmt"
	"os"
	"os/exec"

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
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "status", "":
		return claudeAuth("status")
	case "logout":
		return claudeAuth("logout")
	case "login":
		// Interactive (browser / prompts) — needs a real TTY.
		return actions.ClaudeAuthLogin()
	default:
		fmt.Fprintln(os.Stderr,
			"polaris: usage: polaris account [status|login|logout]")
		return 2
	}
}

// claudeAuth runs a non-interactive `claude auth <verb>` and passes
// claude's own output straight through (status/logout are safe to
// capture; login is not — that's handled separately).
func claudeAuth(verb string) int {
	claudeBin := claudebin.Path()
	if claudeBin == "" {
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg)
		return 1
	}
	cmd := exec.Command(claudeBin, "auth", verb)
	cmd.Env = claudebin.EnsurePATH(os.Environ())
	out, err := cmd.CombinedOutput()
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
