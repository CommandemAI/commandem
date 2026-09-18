package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexaccount"
	"github.com/CommandemAI/commandem/internal/codexbin"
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
	agent, _ := cmd.Flags().GetString("agent")
	if agent == "codex" {
		return cmdCodexAccount(cmd.Context(), args, asJSON)
	}
	if agent != "" && agent != "claude" {
		fmt.Fprintln(os.Stderr, "commandem: account --agent supports claude or codex")
		return 2
	}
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

func cmdCodexAccount(ctx context.Context, args []string, asJSON bool) int {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	name := codexaccount.DefaultName
	if len(args) > 1 {
		name = args[1]
	}
	switch sub {
	case "list":
		profiles, err := codexaccount.List()
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		type safeProfile struct {
			Name    string `json:"name"`
			Managed bool   `json:"managed"`
		}
		out := make([]safeProfile, 0, len(profiles))
		for _, p := range profiles {
			out = append(out, safeProfile{Name: p.Name, Managed: p.Managed})
		}
		if asJSON {
			return emitJSON(map[string]any{"agent": "codex", "accounts": out})
		}
		for _, p := range out {
			label := "inherited"
			if p.Managed {
				label = "isolated"
			}
			fmt.Printf("%s\t%s\n", p.Name, label)
		}
		return 0
	case "add":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent codex add <name>")
			return 2
		}
		p, err := codexaccount.Add(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if asJSON {
			return emitJSON(map[string]any{"agent": "codex", "name": p.Name, "managed": true})
		}
		fmt.Printf("commandem: created isolated Codex account %q; sign in with `commandem account --agent codex login %s`.\n", p.Name, p.Name)
		return 0
	case "remove":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent codex remove <name>")
			return 2
		}
		if err := codexaccount.Remove(name); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		fmt.Printf("commandem: forgot Codex account %q; its credential directory was preserved.\n", name)
		return 0
	case "status", "login", "logout":
		if len(args) > 2 {
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent codex "+sub+" [name]")
			return 2
		}
		p, err := codexaccount.Resolve(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if sub == "login" {
			return actions.OpenProviderSignInAt("codex", p.Home)
		}
		if sub == "status" {
			return cmdCheckProviderAccountAt(ctx, "codex", p.Home, p.Name)
		}
		command := codexbin.CommandAt(ctx, p.Home, "logout")
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		if err := command.Run(); err != nil {
			return 1
		}
		return 0
	default:
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent codex [list|add|remove|status|login|logout] [name]")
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
			emitJSON(map[string]any{"logged_in": false, "detail": claudebin.NotFoundMsg})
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
		emitJSON(map[string]any{"logged_in": err == nil, "detail": strings.TrimSpace(string(out))})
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
