package main

// `commandem persona` (alias `commandem guardrails`) -- Guardrails, the security
// personas: named postures that bundle the
// standing-directive modules + the policy floor + the agent autonomy tier, so
// you pick a security level once instead of tuning every knob.
//
//	commandem persona                 list personas + your current posture
//	commandem persona show regulated  what a persona sets
//	commandem persona apply solo      apply it globally (confirms unless --yes)
//	commandem persona apply x --dry-run   preview without writing
//
// Apply is GLOBAL (the default posture across projects). It writes the directive
// module config + the floor + the autonomy pref; directives then propagate with
// `commandem brief --apply`, and the autonomy default takes effect on the next
// agent/chat start.

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/persona"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/support"
)

func cmdPersona(cmd *cobra.Command, args []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")

	if len(args) == 0 || args[0] == "ls" || args[0] == "list" {
		return personaList(jsonOut)
	}
	switch args[0] {
	case "show":
		if len(args) < 2 {
			fmt.Fprintf(os.Stderr, "commandem: `persona show` needs a name (%s).\n", strings.Join(persona.IDs(), ", "))
			return 2
		}
		p, ok := persona.Find(strings.ToLower(args[1]))
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: unknown persona %q (%s).\n", args[1], strings.Join(persona.IDs(), ", "))
			return 2
		}
		return personaShow(p, jsonOut)
	case "apply":
		if len(args) < 2 {
			fmt.Fprintf(os.Stderr, "commandem: `persona apply` needs a name (%s).\n", strings.Join(persona.IDs(), ", "))
			return 2
		}
		p, ok := persona.Find(strings.ToLower(args[1]))
		if !ok {
			fmt.Fprintf(os.Stderr, "commandem: unknown persona %q (%s).\n", args[1], strings.Join(persona.IDs(), ", "))
			return 2
		}
		dryRun, _ := cmd.Flags().GetBool("dry-run")
		yes, _ := cmd.Flags().GetBool("yes")
		return personaApply(p, dryRun, yes)
	default:
		// Bare name -> show it (the "persona regulated" shorthand).
		if p, ok := persona.Find(strings.ToLower(args[0])); ok {
			return personaShow(p, jsonOut)
		}
		fmt.Fprintf(os.Stderr, "commandem: unknown persona action/name %q (ls | show <name> | apply <name>).\n", args[0])
		return 2
	}
}

// currentPosture reads the persistent posture (module config + floor + autonomy)
// so `ls` can mark the active persona (or show "custom" when none matches).
func currentPosture() (brief.ModuleConfig, bool, string, string) {
	mods := brief.LoadModuleConfig()
	floor := floorFullyLifted()
	auto := "standard"
	if p, err := support.LoadPreferences(); err == nil && strings.TrimSpace(p.Autonomy) != "" {
		auto = p.Autonomy
	}
	floorMode := policy.EffectiveFor("").FloorMode
	if floorMode == "" {
		floorMode = "hard"
	}
	return mods, floor, auto, floorMode
}

// floorFullyLifted reports whether EVERY shipped floor entry is currently lifted.
func floorFullyLifted() bool {
	eff := policy.EffectiveFor("")
	lifted := map[string]bool{}
	for _, l := range eff.Lifts {
		lifted[l.Entry] = true
	}
	floor := policy.DefaultFloor()
	for _, e := range floor {
		if !lifted[e] {
			return false
		}
	}
	return len(floor) > 0
}

func activePersonaID() string {
	mods, floor, auto, floorMode := currentPosture()
	for _, p := range persona.Builtins() {
		if p.Matches(mods, floor, auto, floorMode) {
			return p.ID
		}
	}
	return "" // a hand-customized posture matches no preset
}

func personaList(jsonOut bool) int {
	active := activePersonaID()
	if jsonOut {
		return emitJSON(map[string]any{
			"personas": persona.Builtins(),
			"active":   active, // "" = custom
		})
	}
	fmt.Println("Guardrails (bundle: directives + policy floor + autonomy):")
	fmt.Println()
	for _, p := range persona.Builtins() {
		mark := "  "
		if p.ID == active {
			mark = "> "
		}
		fmt.Printf("%s%-10s %s\n", mark, p.ID, p.Title)
		fmt.Printf("             %s\n", wrapIndent(p.Description, 13, 74))
	}
	fmt.Println()
	if active == "" {
		fmt.Println("  Your current posture is CUSTOM (matches no preset).")
	} else {
		fmt.Printf("  Active: %s (matches your current posture).\n", active)
	}
	fmt.Println("  Inspect: commandem persona show <name>   Apply: commandem persona apply <name>")
	return 0
}

func personaShow(p persona.Persona, jsonOut bool) int {
	if jsonOut {
		return emitJSON(map[string]any{"persona": p})
	}
	fmt.Printf("%s -- %s\n\n", p.ID, p.Title)
	fmt.Println(wrapIndent(p.Description, 0, 76))
	fmt.Println()
	fmt.Println("  Sets:")
	fmt.Printf("    Autonomy:  %s\n", p.Autonomy)
	fmt.Printf("    Floor:     %s\n", floorPhrase(p.FloorLifted))
	fmt.Printf("    Hardness:  %s\n", floorModePhrase(p.EffectiveFloorMode()))
	fmt.Println("    Directives:")
	fmt.Print(indentLines(p.Modules.Render(), "      "))
	if strings.TrimSpace(p.Modules.Render()) == "" {
		fmt.Println("      (none)")
	}
	return 0
}

func personaApply(p persona.Persona, dryRun, yes bool) int {
	if dryRun {
		fmt.Printf("Would apply persona %q (%s), GLOBALLY:\n", p.ID, p.Title)
		fmt.Printf("  autonomy -> %s\n", p.Autonomy)
		fmt.Printf("  floor    -> %s\n", floorPhrase(p.FloorLifted))
		fmt.Printf("  hardness -> %s\n", floorModePhrase(p.EffectiveFloorMode()))
		fmt.Printf("  directive modules -> %s\n", moduleSummary(p.Modules))
		fmt.Println("  (dry run -- nothing written)")
		return 0
	}
	if !yes {
		fmt.Printf("Apply persona %q (%s) GLOBALLY? This sets your directives, guardrail\n", p.ID, p.Title)
		fmt.Printf("floor, and autonomy default (%s). [y/N] ", p.Autonomy)
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 1
		}
	}

	// 1) Directive modules.
	if err := brief.SaveModuleConfig(brief.LoadModuleConfig().WithCore(p.Modules)); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save directives: %v\n", err)
		return 1
	}
	fmt.Printf("  directives set (%s)\n", moduleSummary(p.Modules))

	// 2) Policy floor (serialized like every other policy mutation).
	if code := withPolicyLock(func() int { return policyFloorGlobal(p.FloorLifted) }); code != 0 {
		return code
	}
	// 2b) Floor HARDNESS (hard | disclosed). Writing it is the p83 wiring: the
	// persona owns the hardness, so applying a preset re-hardens (or, for solo,
	// discloses) rather than leaving a prior mode lingering.
	if code := withPolicyLock(func() int { return policyFloorMode(p.EffectiveFloorMode()) }); code != 0 {
		return code
	}

	// 3) Autonomy default (seeds COMMANDEM_CHAT_AUTONOMY via prefs). Routed
	// through MutatePreferences (load fresh, mutate, save, all under one
	// lock) rather than an earlier Load+mutate+Save -- see
	// MutatePreferences's doc comment: a stale snapshot would otherwise
	// re-clobber a concurrent writer's unrelated change the instant this
	// command saves.
	if err := support.MutatePreferences(func(prefs *support.Preferences) error {
		prefs.Autonomy = p.Autonomy
		return nil
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save autonomy pref: %v\n", err)
		return 1
	}
	fmt.Printf("  autonomy default -> %s\n", p.Autonomy)

	fmt.Printf("\nApplied persona %q. Next:\n", p.ID)
	fmt.Println("  - `commandem brief --apply` to propagate the directives into your projects' CLAUDE.md.")
	fmt.Println("  - The autonomy default takes effect on the next agent/chat start (relaunch the app).")
	return 0
}

func floorPhrase(lifted bool) string {
	if lifted {
		return "DISABLED (whole floor lifted -- egress permitted)"
	}
	return "intact (full deny floor: egress/publish/history denied)"
}

func floorModePhrase(mode string) string {
	if mode == "disclosed" {
		return "disclosed (retired key; every floor entry is liftable by your own unsafe_allow, disclosed at spawn)"
	}
	return "hard (retired key; every floor entry is liftable by your own unsafe_allow, disclosed at spawn)"
}

func moduleSummary(m brief.ModuleConfig) string {
	var on []string
	for _, s := range m.States() {
		if s.Enabled {
			on = append(on, s.ID)
		}
	}
	if len(on) == 0 {
		return "none"
	}
	return strings.Join(on, "+")
}

// wrapIndent soft-wraps s to width, indenting continuation lines by `indent`
// spaces (the first line is NOT indented -- the caller placed it).
func wrapIndent(s string, indent, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}
	var b strings.Builder
	line := 0
	pad := strings.Repeat(" ", indent)
	for i, w := range words {
		if i > 0 && line+1+len(w) > width {
			b.WriteString("\n" + pad)
			line = 0
		} else if i > 0 {
			b.WriteString(" ")
			line++
		}
		b.WriteString(w)
		line += len(w)
	}
	return b.String()
}

func indentLines(s, pad string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	var b strings.Builder
	for _, ln := range strings.Split(s, "\n") {
		b.WriteString(pad + ln + "\n")
	}
	return b.String()
}
