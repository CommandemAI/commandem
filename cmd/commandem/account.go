package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
)

// cmdAccount preserves the original commandem account Claude-auth shorthand,
// while an explicit --agent enters the provider-neutral named-profile surface.
// Commandem stores names and roots only; every credential remains vendor-owned.
func cmdAccount(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	agent, _ := cmd.Flags().GetString("agent")
	if !cmd.Flags().Changed("agent") {
		return cmdLegacyClaudeAccount(args, asJSON)
	}
	return cmdAgentAccount(cmd.Context(), strings.ToLower(agent), args, asJSON)
}

func cmdLegacyClaudeAccount(args []string, asJSON bool) int {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "status", "":
		return claudeAuthAt("status", asJSON, "")
	case "logout":
		return claudeAuthAt("logout", false, "")
	case "login":
		return actions.ClaudeAuthLogin()
	default:
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem account [--json] [status|login|logout]")
		return 2
	}
}

func cmdAgentAccount(ctx context.Context, agent string, args []string, asJSON bool) int {
	if !agentaccount.Supports(agent) {
		if agent == "antigravity" {
			fmt.Fprintln(os.Stderr, "commandem: Antigravity does not document an isolated profile root; named accounts would share its keyring and are disabled")
		} else {
			fmt.Fprintf(os.Stderr, "commandem: account profiles are unavailable for --agent %s (supported: claude, codex, gemini)\n", agent)
		}
		return 2
	}
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	name := agentaccount.DefaultName
	if len(args) > 1 {
		name = args[1]
	}
	switch sub {
	case "list":
		profiles, err := agentaccount.List(agent)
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
			return emitJSON(map[string]any{"agent": agent, "accounts": out})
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
			fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s add <name>\n", agent)
			return 2
		}
		p, err := agentaccount.Add(agent, name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if asJSON {
			return emitJSON(map[string]any{"agent": agent, "name": p.Name, "managed": true})
		}
		fmt.Printf("commandem: created isolated %s account %q; sign in with `commandem account --agent %s login %s`.\n", agent, p.Name, agent, p.Name)
		return 0
	case "remove":
		if len(args) != 2 {
			fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s remove <name>\n", agent)
			return 2
		}
		if err := agentaccount.Remove(agent, name); err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		fmt.Printf("commandem: forgot %s account %q; its credential directory was preserved.\n", agent, name)
		return 0
	case "status", "login", "logout":
		if len(args) > 2 {
			fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s %s [name]\n", agent, sub)
			return 2
		}
		p, err := agentaccount.Resolve(agent, name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if sub == "login" {
			return actions.OpenProviderSignInAt(agent, p.RuntimeHome(agent))
		}
		if sub == "status" {
			if agent == "gemini" {
				fmt.Fprintln(os.Stderr, "commandem: Gemini CLI exposes no noninteractive account-status command; start sign-in to inspect or change this profile")
				return 2
			}
			return cmdCheckProviderAccountAt(ctx, agent, p.RuntimeHome(agent), p.Name)
		}
		switch agent {
		case "codex":
			command := codexbin.CommandAt(ctx, p.RuntimeHome(agent), "logout")
			command.Stdout, command.Stderr = os.Stdout, os.Stderr
			if command.Run() != nil {
				return 1
			}
			return 0
		case "claude":
			return claudeAuthAt("logout", false, p.RuntimeHome(agent))
		default:
			fmt.Fprintln(os.Stderr, "commandem: Gemini logout is interactive; launch this profile and use its /auth or /logout command")
			return 2
		}
	default:
		fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s [list|add|remove|status|login|logout] [name]\n", agent)
		return 2
	}
}

func claudeAuthAt(verb string, jsonOut bool, profileHome string) int {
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
	cmd.Env = claudebin.CleanEnvAt(profileHome)
	out, err := cmd.CombinedOutput()
	if jsonOut && verb == "status" {
		emitJSON(map[string]any{"logged_in": err == nil, "detail": strings.TrimSpace(string(out))})
		if err != nil {
			return 1
		}
		return 0
	}
	_, _ = os.Stdout.Write(out)
	if err != nil {
		return 1
	}
	if verb == "logout" {
		fmt.Println("commandem: logged out. Use `commandem account login` to sign in again.")
	}
	return 0
}
