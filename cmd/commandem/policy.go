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
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/postureguard"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

var policyTiers = map[string]string{
	"deny": "deny", "ask": "ask", "allow": "allow",
	"unsafe-allow": "unsafe_allow", "unsafe_allow": "unsafe_allow",
}

const policyShort = "Fleet policy: editable never/ask-first/allowed command rules across every repo + agent. All tiers editable (incl. floor lifts via unsafe-allow); lifts are disclosed, never silent. `grants` lists the human-approved exact-operation grants the approval cards save (shared across compatible agents)."

func cmdPolicy(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	primary, _ := cmd.Flags().GetBool("primary")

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
	case "grants":
		// The human-approved exact-operation grants the approval cards save
		// (docs/shared-permissions.md) -- listed here because policy owns BOTH
		// kinds of permission state: hand-authored rules and runtime grants.
		//   policy grants [<pattern>] [--json]     list (optionally one project)
		//   policy grants --revoke <id>            remove one grant
		revoke, _ := cmd.Flags().GetString("revoke")
		if revoke != "" {
			if err := policy.RevokeGrant(revoke); err != nil {
				fmt.Fprintln(os.Stderr, "commandem:", err)
				return 1
			}
		}
		project := ""
		if len(args) > 1 {
			if revoke != "" {
				fmt.Fprintln(os.Stderr, "commandem: --revoke uses an exact grant ID; omit the project argument")
				return 2
			}
			_, name, code := resolve(args[1])
			if code != 0 {
				return code
			}
			project = name
		}
		doc, err := policy.ReadGrants()
		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		if project != "" {
			doc.Grants = policy.GrantsForProject(doc.Grants, project)
		}
		if jsonOut {
			b, _ := json.MarshalIndent(doc, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		if len(doc.Grants) == 0 {
			fmt.Println("commandem: no saved grants. Approval cards save one when you Allow with a Conversation/Project/All-projects scope.")
			return 0
		}
		for _, g := range doc.Grants {
			where := g.Project
			if g.Scope == "global" {
				where = "all projects"
			}
			fmt.Printf("%s  %s  %s  (%s)\n", g.ID, g.Scope, where, g.Provider)
			if !agents.SharedGrantReusable(g) {
				fmt.Println("  Inactive: this saved permission includes a hard-guardrail command. Request a fresh approval or revoke it.")
			}
			for _, a := range g.Actions {
				fmt.Printf("  %s: %s\n", a.Kind, a.Resource)
			}
		}
		return 0
	case "audit":
		n := 20
		if len(args) > 1 {
			if v, err := strconv.Atoi(args[1]); err == nil && v > 0 {
				n = v
			}
		}
		project, _ := cmd.Flags().GetString("project")
		md, _ := cmd.Flags().GetBool("md")
		agent, _ := cmd.Flags().GetString("agent")
		by, _ := cmd.Flags().GetString("by")
		return policyAudit(n, jsonOut, project, md, agent, by)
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
		mode, _ := cmd.Flags().GetString("mode")
		if !cmd.Flags().Changed("mode") {
			if prefs, perr := support.LoadPreferences(); perr == nil {
				mode = prefs.DefaultMode
			}
		}
		askMode, merr := agentpolicy.AskModeFor(mode)
		if merr != nil {
			fmt.Fprintln(os.Stderr, "commandem: policy test --mode:", merr)
			return 2
		}
		return policyTest(command, wd, name, jsonOut, mode, askMode)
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
		// `policy add <tier> "<pattern>" [<project>]` -- with a trailing
		// project pattern the rule lands in THAT repo's manifest [policy]
		// table (versioned with the code it governs); without one it edits
		// the global policy.toml. The pattern arg is one (quoted) argv.
		pattern := strings.TrimSpace(args[2])
		projPat := ""
		if len(args) > 3 {
			projPat = args[3]
		}
		if projPat != "" {
			wd, name, code := resolve(projPat)
			if code != 0 {
				return code
			}
			if code := guardWriteTarget(wd, name, primary); code != 0 {
				return code
			}
			return withPolicyLock(func() int { return policyEditProject(tier, pattern, wd, name, args[0] == "add") })
		}
		return withPolicyLock(func() int { return policyEditGlobal(tier, pattern, args[0] == "add") })
	case "floor-mode":
		// Persona-scoped hardness knob (owner decision 2026-07-27). GLOBAL
		// only by design: a per-repo mode would reopen the 07-24
		// self-escalation (the registry-scoped variant is the recorded
		// next slice). Show with no arg; set with hard|disclosed.
		if len(args) < 2 {
			mode := policy.LoadGlobal().FloorMode
			if mode == "" {
				mode = "hard"
			}
			fmt.Printf("floor_mode = %s\n", mode)
			return 0
		}
		want := args[1]
		if want != "hard" && want != "disclosed" {
			fmt.Fprintln(os.Stderr, "commandem: floor-mode takes hard or disclosed.")
			return 2
		}
		return withPolicyLock(func() int { return policyFloorMode(want) })

	case "disable-floor", "restore-floor":
		// One-click bulk lift/restore of the ENTIRE shipped floor (all
		// DefaultFloor entries) in one atomic write -- the backend for the
		// app's "disable all guardrails" toggle. Scoped GLOBAL (default) or
		// per-project via a trailing pattern, exactly like add/rm. User
		// decision 2026-07-20: convenience over friction; the disclosure
		// invariant is preserved (the lift is visible in policy ls/test and
		// disclosed on stderr at every run spawn -- it never escalates
		// silently). Non-floor unsafe_allow entries are left untouched.
		disable := args[0] == "disable-floor"
		projPat := ""
		if len(args) > 1 {
			projPat = args[1]
		}
		if projPat != "" {
			wd, name, code := resolve(projPat)
			if code != 0 {
				return code
			}
			if code := guardWriteTarget(wd, name, primary); code != 0 {
				return code
			}
			return withPolicyLock(func() int { return policyFloorProject(wd, name, disable) })
		}
		return withPolicyLock(func() int { return policyFloorGlobal(disable) })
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
	// An unavailable source (corrupt or unreadable owner or project file) is
	// never shown as healthy: exit 1 with the stderr diagnostic, always. Stdout
	// stays empty for --json (recorded refusal, 6043fc49e9). The human readout
	// names each unavailable source and lists no rules, because merged defaults
	// would read as that source's rules (a corrupt owner file may hold denies
	// or lifts that the listing cannot know).
	eff := policy.EffectiveFor(workingDir)
	if err := eff.ReadError(); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		if !jsonOut {
			scope := "global"
			if projectName != "" {
				scope = projectName
			}
			fmt.Printf("Effective policy (%s): UNAVAILABLE\n", scope)
			for _, u := range eff.Unavailable {
				fmt.Printf("  UNAVAILABLE  %s rules: %s\n", u.Source, u.Reason)
			}
			fmt.Println("  No rules are listed: the rules in an unavailable source cannot be known, and shipped defaults would misstate them.")
		}
		return 1
	}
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
	fmt.Println("  Other named-tool syntax is not enforceable as a named tool: named-tool rules are supported for WebFetch only; command-prefix matching still applies.")
	if len(eff.Lifts) > 0 {
		fmt.Println()
		for _, l := range eff.Lifts {
			fmt.Printf("  LIFTED  %-24s floor entry PERMITTED by unsafe_allow (%s policy)\n",
				policy.FriendlyName(l.Entry), l.Source)
		}
	}
	for _, line := range eff.DisclosureLines() {
		if strings.Contains(line, "IGNORED") {
			fmt.Printf("  %s\n", line)
		}
	}
	for _, tier := range []struct{ id, title string }{
		{policy.TierFloor, "Default-floor entries (judged on resolved targets; stopped unless lifted by unsafe_allow in your own policy)"},
		{policy.TierApproval, "Approval list (always asks, in every mode, unless you lift that exact entry in your own policy)"},
	} {
		fmt.Printf("\n  %s:\n", tier.title)
		for _, e := range policy.NamedEntries() {
			if e.Tier == tier.id {
				fmt.Printf("    %-22s %-9s %s\n", e.Name, namedEntryState(eff, e), e.Summary)
			}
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

func policyTest(command, workingDir, projectName string, jsonOut bool, mode string, askMode bool) int {
	eff := policy.EffectiveFor(workingDir)
	if err := eff.ReadError(); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	verdict, rule := eff.Test(command)
	// Named floor entries (FA-10): the classifier can only tighten a verdict.
	var named *agentpolicy.Hit
	nv, h, disclosed := namedVerdictFor(eff, command, workingDir, askMode)
	if nv != "" && (verdict == "allow" || (verdict == "ask" && nv == "deny")) {
		verdict, named = nv, h
		rule = policy.Rule{Entry: h.Entry, Tier: nv, Source: "floor"}
	}
	exitCode := 0
	if verdict == "deny" {
		exitCode = 1
	}
	reason := ""
	if verdict == "ask" {
		reason = eff.NarrowExceptionReason(command)
	}
	unattended := verdict
	if verdict == "ask" {
		unattended = "deny" // no human to ask
	}
	if jsonOut {
		result := map[string]any{
			"command": command, "project": projectName,
			"verdict": verdict, "unattended_verdict": unattended,
			"rule": rule,
		}
		if reason != "" {
			result["reason"] = reason
		}
		if named != nil {
			result["named"] = named
		}
		if mode != "" {
			result["mode"] = mode
		}
		if len(disclosed) > 0 {
			result["disclosed"] = disclosed
		}
		if code := emitJSON(result); code != 0 {
			return code
		}
		return exitCode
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
		if reason != "" {
			fmt.Println("      " + reason)
		}
		fmt.Println("      In an UNATTENDED run (autopilot/runner) this is DENIED -- no human to ask.")
	default:
		if rule.Entry != "" {
			fmt.Printf("ALLOW %q %s (explicit %s allow: %q).\n", command, scope, rule.Source, policy.FriendlyName(rule.Entry))
		} else {
			fmt.Printf("ALLOW %q %s (no rule matches).\n", command, scope)
		}
	}
	if named != nil {
		if named.Entry == policy.EntryUnclassifiable {
			fmt.Printf("      %s: %s (%s). This entry cannot be lifted.\n", named.Entry, named.Why, named.Target)
		} else {
			fmt.Printf("      %s: %s (%s). Lift: unsafe_allow = [%q] in your own policy.\n", named.Entry, named.Why, named.Target, named.Entry)
		}
	}
	for _, h := range disclosed {
		fmt.Printf("      Runs without a card (not Ask mode): %s (%s). Use --mode ask to see it card.\n", h.Why, h.Entry)
	}
	for _, line := range eff.DisclosureLines() {
		fmt.Println("  " + line)
	}
	fmt.Println("  Other named-tool syntax is not enforceable as a named tool: named-tool rules are supported for WebFetch only; command-prefix matching still applies.")
	return exitCode
}

// withPolicyLock serializes a policy MUTATION across processes. Every policy
// add/rm/disable-floor/restore-floor does a read-modify-write on policy.toml (or
// a project manifest), and the app fires each toggle as an independent
// subprocess -- so two rapid edits could interleave two read-modify-writes and
// lose an update (last writer wins). A single cross-process flock around the
// whole edit serializes them. Coarse (one lock for all policy edits) on purpose:
// contention only happens during concurrent edits, which is exactly the race.
func withPolicyLock(fn func() int) int {
	code := 0
	if err := store.WithLock(support.Path("policy.lock"), func() error {
		code = fn()
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: policy lock: %v\n", err)
		return 1
	}
	return code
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
	release, lockErr := store.Lock(path)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock policy: %v\n", lockErr)
		return 1
	}
	defer release()
	defer postureguard.RecordOwnerEdit(path) // owner's own edit: rebase, not blamed on a call

	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := validatePolicyDocument(raw, false); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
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

	lines := collapsePolicyArray(strings.Split(string(raw), "\n"), "", tier, "")
	if len(*list) == 0 {
		lines = tomledit.RemoveKey(lines, tier)
	} else {
		enc := make([]string, 0, len(*list))
		for _, e := range *list {
			enc = append(enc, tomledit.EncString(e))
		}
		lines = tomledit.SetKey(lines, tier, "["+strings.Join(enc, ", ")+"]")
	}
	if err := writePolicyDocument(path, []byte(strings.Join(lines, "\n")), false); err != nil {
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
	if note := liftInertNoteText(tier, norm); note != "" {
		fmt.Print(note)
	}
}

func liftInertNoteText(tier, norm string) string {
	if tier != "unsafe_allow" {
		return ""
	}
	// Named entries (critical-rm, protected-paths, approval:*) are lifted by
	// name through Effective.NamedLifted, not through DefaultFloor.
	if policy.NamedEntryName(norm) != "" {
		return ""
	}
	for _, e := range policy.DefaultFloor() {
		if e == norm {
			return ""
		}
	}
	return fmt.Sprintf("  NOTE: %q is not a shipped floor entry -- unsafe_allow only lifts the floor, so this entry is inert.\n",
		policy.FriendlyName(norm))
}

// policyEditProject adds/removes one pattern in the PROJECT manifest's
// [policy] table -- section-scoped line edits (internal/tomledit), so the
// user's manifest comments, other sections, and the managed roadmap block
// survive byte-for-byte (the [policy] section is always created BEFORE the
// managed block; landing after/inside it was the phase-corruption class).
func policyEditProject(tier, pattern, workingDir, projectName string, add bool) int {
	release, lockErr := registry.LockRoadmap(workingDir)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock manifest: %v\n", lockErr)
		return 1
	}
	defer release()
	if pattern == "" {
		fmt.Fprintln(os.Stderr, "commandem: empty pattern.")
		return 2
	}
	mp := registry.ManifestPath(workingDir)
	raw, err := os.ReadFile(mp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s has no manifest (%v).\n  Run `commandem init` in %s first.\n",
			projectName, err, workingDir)
		return 1
	}

	if err := validatePolicyDocument(raw, true); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	cur := policy.LoadProject(workingDir)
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
			fmt.Printf("commandem: %q is already in %s's %s.\n", pattern, projectName, tier)
			return 0
		}
		*list = append(*list, pattern)
	} else {
		if idx < 0 {
			fmt.Fprintf(os.Stderr, "commandem: %q is not in %s's %s.\n", pattern, projectName, tier)
			return 1
		}
		*list = append((*list)[:idx], (*list)[idx+1:]...)
	}

	const managed = "# >>>" // roadmap managed-block marker family
	lines := collapsePolicyArray(strings.Split(string(raw), "\n"), "policy", tier, managed)
	if len(*list) == 0 {
		lines = tomledit.RemoveKeyInSection(lines, "policy", tier, managed)
	} else {
		enc := make([]string, 0, len(*list))
		for _, e := range *list {
			enc = append(enc, tomledit.EncString(e))
		}
		lines = tomledit.SetKeyInSection(lines, "policy", tier, "["+strings.Join(enc, ", ")+"]", managed)
	}
	if err := writePolicyDocument(mp, []byte(strings.Join(lines, "\n")), true); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	verb := "added to"
	if !add {
		verb = "removed from"
	}
	fmt.Printf("commandem: %q %s %s's %s (%s).\n", pattern, verb, projectName, tier, mp)
	if tier == "unsafe_allow" && add {
		fmt.Printf("  This LIFTS a shipped floor entry FOR %s: %q will be PERMITTED in its agent runs.\n",
			projectName, policy.FriendlyName(norm))
		fmt.Println("  The lift is disclosed on stderr at every run start (no silent escalation).")
	}
	liftInertNote(tier, norm)
	return 0
}

// applyFloorLift returns `existing` unsafe_allow with the ENTIRE shipped floor
// either added (disable=true -> union in every DefaultFloor entry) or removed
// (disable=false -> drop every entry whose normalized form is a floor entry).
// Non-floor entries the user added are always preserved. Existing order is
// kept; newly-added floor entries append in DefaultFloor order.
func applyFloorLift(existing []string, disable bool) []string {
	floor := policy.DefaultFloor()
	floorSet := make(map[string]bool, len(floor))
	for _, e := range floor {
		floorSet[e] = true // DefaultFloor entries are already canonical
	}
	have := make(map[string]bool, len(existing))
	out := make([]string, 0, len(existing)+len(floor))
	for _, e := range existing {
		n := policy.NormalizeEntry(e)
		have[n] = true
		if !disable && floorSet[n] {
			continue // restore: drop floor entries
		}
		out = append(out, e)
	}
	if disable {
		for _, e := range floor {
			if !have[e] {
				out = append(out, e)
			}
		}
	}
	return out
}

// writeUnsafeAllow rewrites just the unsafe_allow key of a policy file
// (global: no section; project: the [policy] section) comment-preservingly.
func writeUnsafeAllow(lines []string, list []string, section, managed string) []string {
	lines = collapsePolicyArray(lines, section, "unsafe_allow", managed)
	remove := func(l []string) []string {
		if section == "" {
			return tomledit.RemoveKey(l, "unsafe_allow")
		}
		return tomledit.RemoveKeyInSection(l, section, "unsafe_allow", managed)
	}
	if len(list) == 0 {
		return remove(lines)
	}
	enc := make([]string, 0, len(list))
	for _, e := range list {
		enc = append(enc, tomledit.EncString(e))
	}
	val := "[" + strings.Join(enc, ", ") + "]"
	if section == "" {
		return tomledit.SetKey(lines, "unsafe_allow", val)
	}
	return tomledit.SetKeyInSection(lines, section, "unsafe_allow", val, managed)
}

// policyFloorGlobal disables (disable=true) or restores the entire shipped
// floor in the global policy.toml, in ONE atomic write.
func policyFloorGlobal(disable bool) int {
	path := policy.GlobalPath()
	release, lockErr := store.Lock(path)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock policy: %v\n", lockErr)
		return 1
	}
	defer release()
	defer postureguard.RecordOwnerEdit(path) // owner's own edit: rebase, not blamed on a call

	raw, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := validatePolicyDocument(raw, false); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if len(raw) == 0 {
		if !disable {
			fmt.Println("commandem: the floor is already fully in effect (no global policy.toml).")
			return 0
		}
		raw = []byte("# commandem fleet policy -- edit by hand or via `commandem policy add|rm`.\n" +
			"# Tiers: deny (never), ask (interactive approval; denied unattended),\n" +
			"# allow (overrides ask), unsafe_allow (LIFTS a shipped floor entry --\n" +
			"# explicit + disclosed at every run start).\n\n")
	}
	cur := policy.LoadGlobal()
	cur.UnsafeAllow = applyFloorLift(cur.UnsafeAllow, disable)
	lines := writeUnsafeAllow(strings.Split(string(raw), "\n"), cur.UnsafeAllow, "", "")
	if err := writePolicyDocument(path, []byte(strings.Join(lines, "\n")), false); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	printFloorResult(disable, "all projects", path, policy.EffectiveFor(""))
	return 0
}

// policyFloorProject does the same for one project's manifest [policy] table.
func policyFloorProject(workingDir, projectName string, disable bool) int {
	release, lockErr := registry.LockRoadmap(workingDir)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock manifest: %v\n", lockErr)
		return 1
	}
	defer release()
	mp := registry.ManifestPath(workingDir)
	raw, err := os.ReadFile(mp)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s has no manifest (%v).\n  Run `commandem init` in %s first.\n",
			projectName, err, workingDir)
		return 1
	}
	if err := validatePolicyDocument(raw, true); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	cur := policy.LoadProject(workingDir)
	cur.UnsafeAllow = applyFloorLift(cur.UnsafeAllow, disable)
	const managed = "# >>>"
	lines := writeUnsafeAllow(strings.Split(string(raw), "\n"), cur.UnsafeAllow, "policy", managed)
	if err := writePolicyDocument(mp, []byte(strings.Join(lines, "\n")), true); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	printFloorResult(disable, projectName, mp, policy.EffectiveFor(workingDir))
	return 0
}

// printFloorResult prints the disclosure-preserving confirmation. `eff` is the
// effective policy AFTER the write, so restore can tell the truth: a project
// restore-floor cannot clear a GLOBAL lift, so we only claim "fully restored"
// when no lifts remain from ANY scope -- otherwise we name the survivors
// instead of falsely announcing the floor is back.
func printFloorResult(disable bool, scope, path string, eff policy.Effective) {
	if disable {
		fmt.Printf("commandem: GUARDRAIL FLOOR DISABLED for %s (%s).\n", scope, path)
		fmt.Println("  Every shipped floor entry (git push, ssh, aws, curl, publishers, WebFetch, ...)")
		fmt.Println("  is now PERMITTED in agent runs. This is disclosed on stderr at every run spawn")
		fmt.Println("  and shown by `commandem policy ls` / `policy test`. Re-enable with `commandem policy restore-floor`.")
		return
	}
	if len(eff.Lifts) == 0 {
		fmt.Printf("commandem: guardrail floor RESTORED for %s (%s).\n", scope, path)
		fmt.Println("  The full deny floor is back in effect (any non-floor unsafe_allow entries were kept).")
		return
	}
	// Floor entries cleared at THIS scope, but lifts remain from another scope.
	fmt.Printf("commandem: floor entries cleared for %s (%s), but %d lift(s) REMAIN from another scope:\n",
		scope, path, len(eff.Lifts))
	for _, l := range eff.Lifts {
		fmt.Printf("    %-24s (%s policy)\n", policy.FriendlyName(l.Entry), l.Source)
	}
	fmt.Println("  Those commands are STILL PERMITTED. Run `commandem policy restore-floor` at that scope to fully re-deny.")
}

// policyAudit shows the most recent gate decisions from policy_audit.jsonl --
// who was asked what, and what they said (the history half of the disclosure
// invariant; live pending asks are the approvals inbox).
// auditWhy maps a gate-decision kind to a plain-language reason for the
// decision-log export -- so the log reads as "why", not an internal token.
func auditWhy(kind, decision string) string {
	switch kind {
	case "override":
		if decision == "allow" {
			return "hard-floor lift, disclosed (owner unsafe_allow)"
		}
		return "protected floor tool, not lifted"
	case "elevated":
		if decision == "allow" {
			return "liftable-floor tool, permitted (unsafe_allow)"
		}
		return "liftable-floor tool, denied"
	case "ask":
		return "ask-tier rule (prompted)"
	case "session-allow":
		return "always-allowed this session"
	default: // "gate" / ""
		if decision == "allow" {
			return "auto-approved (reversible/local, not denied by policy)"
		}
		return "gated"
	}
}

func policyAudit(n int, jsonOut bool, project string, md bool, agent, by string) int {
	switch by {
	case "", "cause", "resolution", "decision", "mode":
	default:
		fmt.Fprintf(os.Stderr, "commandem: policy audit --by %q: want cause, resolution, decision or mode\n", by)
		return 2
	}
	path := support.Path("policy_audit.jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		if jsonOut {
			return emitJSON(map[string]any{"audit": []any{}})
		}
		fmt.Println("No policy audit entries yet (gate decisions land in " + path + ").")
		return 0
	}
	type entry struct {
		TS       string `json:"ts"`
		Project  string `json:"project"`
		Tool     string `json:"tool"`
		Preview  string `json:"preview"`
		Kind     string `json:"kind"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
		// Approval journal fields (additive; absent on pre-journal rows).
		V          int      `json:"v,omitempty"`
		ID         string   `json:"id,omitempty"`
		Agent      string   `json:"agent,omitempty"`
		Mode       string   `json:"mode,omitempty"`
		Cause      string   `json:"cause,omitempty"`
		Causes     []string `json:"causes,omitempty"`
		Prompted   *bool    `json:"prompted,omitempty"`
		Resolution string   `json:"resolution,omitempty"`
		Decider    string   `json:"decider,omitempty"`
		EvalMS     int64    `json:"eval_ms,omitempty"`
		WaitMS     int64    `json:"wait_ms,omitempty"`
		PreviewCut bool     `json:"preview_cut,omitempty"`
		ArgsHash   string   `json:"args_hash,omitempty"`
		Incognito  bool     `json:"incognito,omitempty"`

		Stage          string `json:"stage,omitempty"`
		ApprovalSource string `json:"approval_source,omitempty"`
		ApprovalReason string `json:"approval_reason,omitempty"`

		// Package FA-2 (additive, optional).
		Rule       string `json:"rule,omitempty"`
		RuleSource string `json:"rule_source,omitempty"`
		Account    string `json:"account,omitempty"`
	}
	// Parse ALL lines first, THEN filter by project, THEN tail -- so `--project`
	// returns the last N for that project, not N-across-all-then-filtered.
	var all []entry
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e entry
		if json.Unmarshal([]byte(l), &e) == nil && e.TS != "" {
			if project != "" && !strings.EqualFold(e.Project, project) {
				continue
			}
			if agent != "" && !strings.EqualFold(e.Agent, agent) {
				continue
			}
			// Decision aggregates and the decision-log export exclude pending
			// card presentations, which have no outcome to count.
			if (by != "" || md) && e.Stage == "presented" {
				continue
			}
			all = append(all, e)
		}
	}
	if by != "" {
		counts := map[string]int{}
		for _, e := range all {
			k := ""
			switch by {
			case "cause":
				k = e.Cause
			case "resolution":
				k = e.Resolution
			case "decision":
				k = e.Decision
			case "mode":
				k = e.Mode
			}
			if k == "" {
				k = "unrecorded"
			}
			counts[k]++
		}
		if jsonOut {
			return emitJSON(map[string]any{"audit_counts": map[string]any{
				"by": by, "agent": agent, "project": project, "total": len(all), "counts": counts}})
		}
		keys := make([]string, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if counts[keys[i]] != counts[keys[j]] {
				return counts[keys[i]] > counts[keys[j]]
			}
			return keys[i] < keys[j]
		})
		fmt.Printf("Gate decisions by %s (%d total):\n\n", by, len(all))
		for _, k := range keys {
			fmt.Printf("  %-24s %d\n", k, counts[k])
		}
		return 0
	}
	entries := all
	if len(entries) > n {
		entries = entries[len(entries)-n:]
	}
	if jsonOut {
		return emitJSON(map[string]any{"audit": entries})
	}
	// Markdown DECISION LOG (the "transparent, auditable decision logic" export):
	// every gated call + the disclosed reason it was allowed or denied, in a
	// form you can hand to a reviewer (or a skeptical future-you). auditWhy maps
	// the internal kind to a plain explanation.
	if md {
		scope := "all projects"
		if project != "" {
			scope = project
		}
		fmt.Printf("# Agent decision log (%s)\n\nLast %d gated tool calls, most recent last. Each row is a real decision the guardrail made, with why.\n\n", scope, len(entries))
		fmt.Println("| Time (UTC) | Project | Decision | Why | Tool call |")
		fmt.Println("|---|---|---|---|---|")
		for _, e := range entries {
			cmdStr := strings.ReplaceAll(e.Preview, "|", "\\|")
			cmdStr = strings.ReplaceAll(cmdStr, "\n", " ")
			if len(cmdStr) > 80 {
				cmdStr = cmdStr[:80] + "…"
			}
			fmt.Printf("| %s | %s | %s | %s | `%s` |\n",
				e.TS, e.Project, strings.ToUpper(e.Decision), auditWhy(e.Kind, e.Decision), cmdStr)
		}
		return 0
	}
	if len(entries) == 0 {
		fmt.Println("No policy audit entries yet.")
		return 0
	}
	fmt.Printf("Recent gate decisions (last %d):\n\n", len(entries))
	for _, e := range entries {
		mark := "?"
		switch e.Decision {
		case "allow":
			mark = "ALLOW"
		case "deny":
			mark = "DENY "
		case "pending":
			mark = "ASK"
		}
		kind := e.Kind
		if kind == "" {
			kind = "gate"
		}
		preview := e.Preview
		if len(preview) > 48 {
			preview = preview[:47] + "…"
		}
		fmt.Printf("  %s  %-5s %-9s %-14s %s\n",
			e.TS, mark, "["+kind+"]", e.Project, preview)
	}
	return 0
}

// policyFloorMode writes the global floor_mode key (tomledit, comment-safe).
func policyFloorMode(mode string) int {
	path := policy.GlobalPath()
	release, lockErr := store.Lock(path)
	if lockErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: lock policy: %v\n", lockErr)
		return 1
	}
	defer release()
	defer postureguard.RecordOwnerEdit(path) // owner's own edit: rebase, not blamed on a call

	raw, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		fmt.Fprintln(os.Stderr, "commandem:", readErr)
		return 1
	}
	if err := validatePolicyDocument(raw, false); err != nil {
		fmt.Fprintln(os.Stderr, "commandem:", err)
		return 1
	}
	if len(raw) == 0 {
		raw = []byte("# commandem fleet policy -- edit by hand or via `commandem policy add|rm`.\n\n")
	}
	lines := strings.Split(string(raw), "\n")
	if mode == "hard" {
		lines = tomledit.RemoveKey(lines, "floor_mode") // default; keep the file minimal
	} else {
		lines = tomledit.SetKey(lines, "floor_mode", tomledit.EncString(mode))
	}
	if err := writePolicyDocument(path, []byte(strings.Join(lines, "\n")), false); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if mode == "disclosed" {
		fmt.Println("floor_mode = disclosed (retired key): it has no effect. Every floor entry is liftable by your own unsafe_allow; every lift stays disclosed at spawn + in `policy ls`.")
	} else {
		fmt.Println("floor_mode = hard (retired key): it has no effect. Every floor entry is liftable by your own unsafe_allow; a repository manifest never lifts.")
	}
	return 0
}

// collapsePolicyArray finds the complete active assignment with the TOML
// parser, so brackets in strings/comments cannot truncate its boundary. Only
// this owned key is collapsed; the existing editor then sets/removes it.
func collapsePolicyArray(lines []string, section, key, managed string) []string {
	start, end := 0, tomledit.Bound(lines)
	if section != "" {
		var found bool
		start, end, found = tomledit.SectionBounds(lines, section, managed)
		if !found {
			return lines
		}
	}
	for i := start; i < end; i++ {
		text := strings.TrimSpace(lines[i])
		if strings.HasPrefix(text, "#") {
			continue
		}
		equal := strings.IndexByte(text, '=')
		if equal < 0 {
			continue
		}
		lhs := strings.TrimSpace(text[:equal])
		if unquoted, err := strconv.Unquote(lhs); err == nil {
			lhs = unquoted
		}
		lhs = strings.Trim(lhs, "'")
		if lhs != key {
			continue
		}
		for last := i; last < len(lines); last++ {
			var parsed map[string]any
			if toml.Unmarshal([]byte(strings.Join(lines[i:last+1], "\n")), &parsed) == nil {
				out := append([]string(nil), lines[:i]...)
				out = append(out, key+" = []")
				return append(out, lines[last+1:]...)
			}
		}
		return lines // invalid existing document is refused by validation
	}
	return lines
}

func validatePolicyDocument(raw []byte, project bool) error {
	var target any = &policy.Policy{}
	if project {
		target = &struct {
			Policy policy.Policy `toml:"policy"`
		}{}
	}
	if err := toml.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("policy TOML is invalid; refusing to change it: %w", err)
	}
	return nil
}
func writePolicyDocument(path string, raw []byte, project bool) error {
	if err := validatePolicyDocument(raw, project); err != nil {
		return err
	}
	return store.WriteAtomic(path, raw, 0o644)
}
