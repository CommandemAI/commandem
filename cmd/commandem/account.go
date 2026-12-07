package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/codextier"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
)

// cmdAccount preserves the original commandem account Claude-auth shorthand,
// while an explicit --agent enters the provider-neutral named-profile surface.
// Commandem stores names and roots only; every credential remains vendor-owned.
func cmdAccount(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	agent, _ := cmd.Flags().GetString("agent")
	console, _ := cmd.Flags().GetBool("console")
	if console {
		// Refuse up front rather than silently opening the subscription flow:
		// --console changes WHICH account bills the work.
		if cmd.Flags().Changed("agent") && strings.ToLower(agent) != "claude" {
			fmt.Fprintf(os.Stderr, "commandem: --console is only available for --agent claude (Anthropic Console sign-in), not %s\n", agent)
			return 2
		}
		if len(args) == 0 || args[0] != "login" {
			fmt.Fprintln(os.Stderr, "commandem: --console applies only to `account login`")
			return 2
		}
	}
	if !cmd.Flags().Changed("agent") {
		return cmdLegacyClaudeAccount(args, asJSON, console)
	}
	return cmdAgentAccount(cmd, strings.ToLower(agent), args, asJSON)
}

// openProviderSignIn is the Terminal hand-off seam; tests replace it so the
// exact native argv can be asserted without driving osascript.
var openProviderSignIn = actions.OpenProviderSignInWith

// runProviderSignIn is the in-place (embedded terminal) seam used by
// `model --sign-in --embedded`; tests replace it so no native login runs.
var runProviderSignIn = actions.RunProviderSignInWith

func cmdLegacyClaudeAccount(args []string, asJSON, console bool) int {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "status", "":
		return claudeAuthAt("status", asJSON, "")
	case "logout":
		code := claudeAuthAt("logout", false, "")
		if code == 0 {
			agents.InvalidateClaudeWindowShape(agentaccount.DefaultName)
		}
		return code
	case "login":
		// A new login may be a different plan; old window evidence ends here.
		agents.InvalidateClaudeWindowShape(agentaccount.DefaultName)
		if console {
			return openProviderSignIn("claude", "", actions.SignInOptions{Console: true})
		}
		return actions.ClaudeAuthLogin()
	default:
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem account [--json] [status|login|logout]")
		return 2
	}
}

func cmdAgentAccount(cmd *cobra.Command, agent string, args []string, asJSON bool) int {
	if !agentaccount.Supports(agent) {
		fmt.Fprintf(os.Stderr, "commandem: accounts are unavailable for --agent %s (supported: claude, codex, gemini, antigravity; grok too)\n", agent)
		return 2
	}
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
	}
	// Provider metadata support is not native qualification. Refuse these
	// operations before registry resolution, privacy writes or Terminal use.
	if strings.EqualFold(strings.TrimSpace(agent), "grok") {
		agent = "grok"
		switch sub {
		case "logout", "privacy":
			fmt.Fprintln(os.Stderr, "commandem: Grok logout and privacy posture are not qualified; use list, add, remove, status or login")
			return 2
		case "list", "add", "remove", "status", "login":
		default:
			fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent grok [list|add|remove|status|login] [name]")
			return 2
		}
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
			Name          string              `json:"name"`
			Managed       bool                `json:"managed"`
			ProductFamily string              `json:"product_family"`
			Attestation   privacydata.Status  `json:"attestation,omitempty"`
			DataUse       privacydata.Posture `json:"data_use"`
		}
		out := make([]safeProfile, 0, len(profiles))
		for _, p := range profiles {
			family := p.DataUse.ProductFamily
			if family == "" {
				family = agentaccount.DefaultProductFamily(agent)
			}
			out = append(out, safeProfile{
				Name: p.Name, Managed: p.Managed, ProductFamily: family,
				Attestation: p.DataUse.Attestation,
				DataUse:     agentaccount.EffectiveDataUse(agent, p, time.Now()),
			})
		}
		if asJSON {
			return emitJSON(map[string]any{"agent": agent, "accounts": out})
		}
		for _, p := range out {
			label := "inherited"
			if p.Managed {
				label = "isolated"
			}
			if agent == "grok" {
				label = "explicit root"
				if p.Managed {
					label = "prepared state profile"
				}
			}
			fmt.Printf("%s\t%s\t%s\t%s\n", p.Name, label, p.ProductFamily, p.DataUse.Status)
		}
		return 0
	case "tier":
		return cmdCodexTier(cmd, agent, args, name, asJSON)
	case "privacy":
		if len(args) > 2 {
			fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s privacy [name] --product-family <family> [--attestation unknown|no_training|training_eligible]\n", agent)
			return 2
		}
		productFamily, _ := cmd.Flags().GetString("product-family")
		attestation, _ := cmd.Flags().GetString("attestation")
		validFor, _ := cmd.Flags().GetDuration("valid-for")
		profile, err := agentaccount.SetDataUse(agent, name, productFamily, attestation, validFor, time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 2
		}
		posture := agentaccount.EffectiveDataUse(agent, profile, time.Now())
		if asJSON {
			return emitJSON(map[string]any{
				"agent": agent, "name": profile.Name,
				"product_family": profile.DataUse.ProductFamily,
				"attestation":    profile.DataUse.Attestation,
				"data_use":       posture,
			})
		}
		fmt.Printf("commandem: %s/%s privacy posture is %s (%s; registry %s).\n",
			agent, profile.Name, posture.Status, posture.Reason, posture.RegistryRevision)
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
		if agent == "grok" {
			fmt.Printf("commandem: created Grok account %q (its own GROK_HOME); sign in with `commandem account --agent grok login %s`. Sign-in is not verified by Commandem: Grok has no status command.\n", p.Name, p.Name)
			return 0
		}
		if agent == "antigravity" {
			fmt.Printf("commandem: created Antigravity account %q (own HOME, so its conversations, settings and logs are separate).\n"+
				"Sign-in separation is unverified: Antigravity stores its token keyring-first, and it is not yet known whether a sign-in under this home stays apart from your default account. Check with a second real account before relying on it.\n"+
				"Sign in with `commandem account --agent antigravity login %s`.\n", p.Name, p.Name)
			return 0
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
		if agent == "claude" {
			agents.InvalidateClaudeWindowShape(name)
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
			if agent == "antigravity" && p.RuntimeHome(agent) != "" {
				if err := antigravitybin.EnsureHome(p.RuntimeHome(agent)); err != nil {
					fmt.Fprintln(os.Stderr, "commandem:", err)
					return 1
				}
			}
			if agent == "claude" {
				agents.InvalidateClaudeWindowShape(p.Name)
			}
			console, _ := cmd.Flags().GetBool("console")
			return openProviderSignIn(agent, p.RuntimeHome(agent), actions.SignInOptions{Console: console})
		}
		if sub == "status" {
			return cmdCheckProviderAccountAt(cmd.Context(), agent, p.RuntimeHome(agent), p.Name)
		}
		switch agent {
		case "codex":
			command := codexbin.CommandAt(cmd.Context(), p.RuntimeHome(agent), "logout")
			command.Stdout, command.Stderr = os.Stdout, os.Stderr
			if command.Run() != nil {
				return 1
			}
			return 0
		case "claude":
			code := claudeAuthAt("logout", false, p.RuntimeHome(agent))
			if code == 0 {
				agents.InvalidateClaudeWindowShape(p.Name)
			}
			return code
		case "antigravity":
			fmt.Fprintln(os.Stderr, "commandem: Antigravity logout is interactive and has no native command here; launch this account with login and sign out inside agy")
			return 2
		default:
			fmt.Fprintln(os.Stderr, "commandem: Gemini logout is interactive; launch this profile and use its /auth or /logout command")
			return 2
		}
	default:
		fmt.Fprintf(os.Stderr, "commandem: usage: commandem account --agent %s [list|add|remove|privacy|status|login|logout] [name]\n", agent)
		return 2
	}
}

func claudeAuthAt(verb string, jsonOut bool, profileHome string) int {
	if jsonOut && verb == "status" {
		return cmdCheckProviderAccountAt(context.Background(), "claude", profileHome, "")
	}
	claudeBin := claudebin.Path()
	if claudeBin == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg)
		return 1
	}
	cmd := exec.Command(claudeBin, "auth", verb)
	cmd.Env = claudebin.CleanEnvAt(profileHome)
	out, err := cmd.CombinedOutput()
	_, _ = os.Stdout.Write(out)
	if err != nil {
		return 1
	}
	if verb == "logout" {
		fmt.Println("commandem: logged out. Use `commandem account login` to sign in again.")
	}
	return 0
}

// cmdCodexTier shows or sets the per-account Codex service tier override
// (commandem account --agent codex tier [name] [--tier default|priority|clear]).
// An override wins over the codex_service_tier preference. Setting one can
// raise spend (priority), so it is refused inside an unattended agent run or a
// plugin, like the other spend-changing verbs.
func cmdCodexTier(cmd *cobra.Command, agent string, args []string, name string, asJSON bool) int {
	if agent != "codex" {
		fmt.Fprintf(os.Stderr, "commandem: account tier applies only to --agent codex, not %s\n", agent)
		return 2
	}
	if len(args) > 2 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem account --agent codex tier [name] [--tier default|priority|clear]")
		return 2
	}
	value, _ := cmd.Flags().GetString("tier")
	if value == "" {
		tier, ok := codextier.Get(name)
		if !ok {
			tier = "unset"
		}
		if asJSON {
			return emitJSON(map[string]any{"agent": agent, "account": name, "tier": tier})
		}
		fmt.Println(tier)
		return 0
	}
	if value != "clear" && value != codextier.TierDefault && value != codextier.TierPriority {
		fmt.Fprintf(os.Stderr, "commandem: --tier must be default, priority or clear (got %q)\n", value)
		return 2
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintln(os.Stderr, "commandem: `account tier` is refused inside an unattended agent run or a plugin-invoked commandem -- it changes dispatch spend. Run it yourself.")
		return 1
	}
	var err error
	if value == "clear" {
		err = codextier.Clear(name)
	} else {
		err = codextier.Set(name, value)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if asJSON {
		return emitJSON(map[string]any{"agent": agent, "account": name, "tier": value})
	}
	fmt.Printf("%s: codex service tier %s\n", name, value)
	return 0
}
