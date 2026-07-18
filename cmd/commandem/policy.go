package main

// `commandem policy` -- the fleet-policy surface: an EDITABLE never / ask-first
// / allowed command policy applied across every repo and agent commandem
// dispatches. The doctrine (user decision, 2026-07-18): every tier is
// editable, including the shipped default floor (via the explicit
// `unsafe_allow`); the invariant is DISCLOSURE, not immutability -- lifts are
// greppable in config, shown here, and named on stderr at every run spawn.
//
//	commandem policy                       # effective policy (global view)
//	commandem policy --project <pat>       # effective policy for one project
//	commandem policy add deny "terraform apply"
//	commandem policy add ask "docker push"
//	commandem policy add unsafe-allow "git push"   # lift a floor entry (disclosed)
//	commandem policy rm ask "docker push"
//	commandem policy test "git push origin dev" [--project <pat>]
//
// add/rm edit the GLOBAL ~/.../commandem/policy.toml comment-preservingly
// (internal/tomledit, the settings.toml discipline). A per-project [policy]
// table in the repo's commandem.toml is READ + honored + shown; writing it via
// `--project` is phase 2 (hand-author it in the manifest for now).

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

var policyTiers = map[string]string{
	"deny": "deny", "ask": "ask", "allow": "allow",
	"unsafe-allow": "unsafe_allow", "unsafe_allow": "unsafe_allow",
}

func cmdPolicy(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")

	// Project scoping is POSITIONAL per the CLI convention (never --project):
	//   policy [ls] [<pattern>]                  effective policy for a project
	//   policy test "<command>" [<pattern>]      verdict for a project
	// add/rm are global-only in phase 1 (a repo's [policy] table is hand-authored).
	resolve := func(pat string) (string, string, int) {
		if pat == "" {
			return "", "", 0
		}
		p, code := resolveProject(pat)
		if p == nil {
			return "", "", code
		}
		return p.WorkingDir, p.Name, 0
	}

	if len(args) == 0 {
		return policyList("", "", jsonOut)
	}
	if args[0] == "ls" || args[0] == "list" {
		pat := ""
		if len(args) > 1 {
			pat = args[1]
		}
		wd, name, code := resolve(pat)
		if code != 0 {
			return code
		}
		return policyList(wd, name, jsonOut)
	}

	switch args[0] {
	case "test":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "commandem: `policy test` needs a command string, e.g. `commandem policy test \"git push origin dev\"`.")
			return 2
		}
		command := args[1]
		pat := ""
		if len(args) > 2 {
			pat = args[2]
		}
		wd, name, code := resolve(pat)
		if code != 0 {
			return code
		}
		return policyTest(command, wd, name, jsonOut)
	case "add", "rm", "remove":
		if len(args) < 3 {
			fmt.Fprintf(os.Stderr, "commandem: `policy %s` needs <deny|ask|allow|unsafe-allow> \"<pattern>\".\n", args[0])
			return 2
		}
		tier, ok := policyTiers[strings.ToLower(args[1])]
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: unknown tier %q (deny|ask|allow|unsafe-allow).\n", args[1])
			return 2
		}
		pattern := strings.TrimSpace(strings.Join(args[2:], " "))
		if args[0] == "add" {
			return policyEditGlobal(tier, pattern, true)
		}
		return policyEditGlobal(tier, pattern, false)
	default:
		// Not an action: treat it as a project pattern for ls (the common
		// "show me this project's policy" shorthand).
		wd, name, code := resolve(args[0])
		if code != 0 {
			return code
		}
		return policyList(wd, name, jsonOut)
	}
}

func policyList(workingDir, projectName string, jsonOut bool) int {
	eff := policy.EffectiveFor(workingDir)
	if jsonOut {
		return emitJSON(map[string]any{
			"project":     projectName,
			"global_path": policy.GlobalPath(),
			"effective":   eff,
		})
	}
	scope := "global"
	if projectName != "" {
		scope = projectName
	}
	fmt.Printf("Effective policy (%s):\n", scope)
	if len(eff.Lifts) > 0 {
		fmt.Println()
		for _, l := range eff.Lifts {
			fmt.Printf("  LIFTED  %-24s floor entry PERMITTED by unsafe_allow (%s policy)\n",
				policy.FriendlyName(l.Entry), l.Source)
		}
	}
	printTier := func(title string, rules []policy.Rule) {
		if len(rules) == 0 {
			return
		}
		fmt.Printf("\n  %s:\n", title)
		for _, r := range rules {
			fmt.Printf("    %-28s (%s)\n", policy.FriendlyName(r.Entry), r.Source)
		}
	}
	printTier("never (deny)", eff.Deny)
	printTier("ask first (interactive; DENIED in unattended runs)", eff.Ask)
	printTier("explicitly allowed", eff.Allow)
	fmt.Printf("\n  Edit: commandem policy add|rm <tier> \"<pattern>\"   (global: %s)\n", policy.GlobalPath())
	fmt.Println("  Check a command: commandem policy test \"<command>\"")
	return 0
}

func policyTest(command, workingDir, projectName string, jsonOut bool) int {
	eff := policy.EffectiveFor(workingDir)
	verdict, rule := eff.Test(command)
	unattended := verdict
	if verdict == "ask" {
		unattended = "deny" // no human to ask
	}
	if jsonOut {
		return emitJSON(map[string]any{
			"command": command, "project": projectName,
			"verdict": verdict, "unattended_verdict": unattended,
			"rule": rule,
		})
	}
	scope := "globally"
	if projectName != "" {
		scope = "for " + projectName
	}
	switch verdict {
	case "deny":
		fmt.Printf("DENY  %q is denied %s (%s: %q).\n", command, scope, rule.Source, policy.FriendlyName(rule.Entry))
	case "ask":
		fmt.Printf("ASK   %q requires interactive approval %s (%s: %q).\n", command, scope, rule.Source, policy.FriendlyName(rule.Entry))
		fmt.Println("      In an UNATTENDED run (autopilot/runner) this is DENIED -- no human to ask.")
	default:
		if rule.Entry != "" {
			fmt.Printf("ALLOW %q %s (explicit %s allow: %q).\n", command, scope, rule.Source, policy.FriendlyName(rule.Entry))
		} else {
			fmt.Printf("ALLOW %q %s (no rule matches).\n", command, scope)
		}
	}
	return 0
}

// policyEditGlobal adds/removes one pattern in a tier of the global
// policy.toml, editing the file comment-preservingly (one single-line TOML
// array per tier key, via internal/tomledit -- the settings.toml discipline:
// a hand-editable file that programmatic writes never bulldoze).
func policyEditGlobal(tier, pattern string, add bool) int {
	if pattern == "" {
		fmt.Fprintln(os.Stderr, "commandem: empty pattern.")
		return 2
	}
	path := policy.GlobalPath()
	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if len(raw) == 0 {
		raw = []byte("# commandem fleet policy -- edit by hand or via `commandem policy add|rm`.\n" +
			"# Tiers: deny (never), ask (interactive approval; denied unattended),\n" +
			"# allow (overrides ask), unsafe_allow (LIFTS a shipped floor entry --\n" +
			"# explicit + disclosed at every run start).\n\n")
	}

	cur := policy.LoadGlobal()
	list := map[string]*[]string{
		"deny": &cur.Deny, "ask": &cur.Ask,
		"allow": &cur.Allow, "unsafe_allow": &cur.UnsafeAllow,
	}[tier]

	norm := policy.NormalizeEntry(pattern)
	idx := -1
	for i, e := range *list {
		if policy.NormalizeEntry(e) == norm {
			idx = i
			break
		}
	}
	if add {
		if idx >= 0 {
			fmt.Printf("commandem: %q is already in %s.\n", pattern, tier)
			return 0
		}
		*list = append(*list, pattern)
	} else {
		if idx < 0 {
			fmt.Fprintf(os.Stderr, "commandem: %q is not in %s.\n", pattern, tier)
			return 1
		}
		*list = append((*list)[:idx], (*list)[idx+1:]...)
	}

	lines := strings.Split(string(raw), "\n")
	if len(*list) == 0 {
		lines = tomledit.RemoveKey(lines, tier)
	} else {
		enc := make([]string, 0, len(*list))
		for _, e := range *list {
			enc = append(enc, tomledit.EncString(e))
		}
		lines = tomledit.SetKey(lines, tier, "["+strings.Join(enc, ", ")+"]")
	}
	if err := store.WriteAtomic(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	verb := "added to"
	if !add {
		verb = "removed from"
	}
	fmt.Printf("commandem: %q %s %s (%s).\n", pattern, verb, tier, path)
	if tier == "unsafe_allow" && add {
		fmt.Printf("  This LIFTS a shipped floor entry: %q will be PERMITTED in agent runs.\n", policy.FriendlyName(norm))
		fmt.Println("  The lift is disclosed on stderr at every run start (no silent escalation).")
	}
	if tier == "ask" && add {
		fmt.Println("  Ask-first gates interactive chat; UNATTENDED runs (autopilot/runner) DENY it.")
	}
	liftInertNote(tier, norm)
	return 0
}

// liftInertNote warns when an unsafe_allow names something that is not a floor
// entry (it would be a no-op: lifts only reach the shipped floor).
func liftInertNote(tier, norm string) {
	if tier != "unsafe_allow" {
		return
	}
	for _, e := range policy.DefaultFloor() {
		if e == norm {
			return
		}
	}
	fmt.Printf("  NOTE: %q is not a shipped floor entry -- unsafe_allow only lifts the floor, so this entry is inert.\n",
		policy.FriendlyName(norm))
}
