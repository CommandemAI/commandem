package main

// `commandem onboard` configures the STANDARD directive modules -- the opt-in,
// parameterized fleet rules (privacy / secrets / finish-honestly / commit
// hygiene, plus bundled workflow modules such as ask-options and workbench) that render above your directives.md prose and propagate through
// `commandem brief` into every project's CLAUDE.md. It edits the machine-managed
// module config; run `commandem brief` afterward to preview + propagate.
//
//	commandem onboard                       list modules + state
//	commandem onboard --enable finish       turn a module on
//	commandem onboard --disable commit      turn a module off
//	commandem onboard --set privacy.pseudonym=Scarcrux
//	commandem onboard --set finish.tests=remote
//	commandem onboard --preview             show the rendered directive text
//	commandem onboard --json                machine-readable state

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/commitidentity"
)

// onboardSyncCommitIdentity keeps `onboard --set privacy.*` and the Commit
// identity setting from disagreeing. Returns a non-zero exit code on refusal.
func onboardSyncCommitIdentity(param string, cfg *brief.ModuleConfig) int {
	if param != "privacy.hide_email" && param != "privacy.pseudonym" {
		return 0
	}
	ci, err := commitidentity.Load()
	if err != nil {
		return 0
	}
	owned, hideEmail, _ := ci.DirectiveOverlay()
	if !owned {
		return 0
	}
	switch param {
	case "privacy.hide_email":
		if hideEmail && !cfg.Privacy.HideEmail {
			fmt.Fprintln(os.Stderr, "commandem: the commit identity is set to a GitHub noreply address, so hide_email stays on. Change it with `commandem identity --mode leave --apply` (or another mode).")
			return 2
		}
	case "privacy.pseudonym":
		if ci.Name == cfg.Privacy.Pseudonym {
			return 0
		}
		ci.Name = cfg.Privacy.Pseudonym
		if err := commitidentity.Save(ci); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: save commit identity: %v\n", err)
			return 1
		}
		fmt.Fprintln(os.Stderr, "commandem: note: the commit identity's author name now matches. Run `commandem identity --apply` to write it to your repositories.")
	}
	return 0
}

func cmdOnboard(cmd *cobra.Command, _ []string) int {
	enable, _ := cmd.Flags().GetString("enable")
	disable, _ := cmd.Flags().GetString("disable")
	setKV, _ := cmd.Flags().GetString("set")
	preview, _ := cmd.Flags().GetBool("preview")
	jsonOut, _ := cmd.Flags().GetBool("json")

	cfg := brief.LoadModuleConfig()

	// Mutations (any of --enable/--disable/--set) persist, then fall through
	// to the listing so the user sees the new state.
	mutated := false
	if enable != "" {
		if err := cfg.SetEnabled(strings.ToLower(enable), true); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		mutated = true
	}
	if disable != "" {
		if err := cfg.SetEnabled(strings.ToLower(disable), false); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		mutated = true
	}
	if setKV != "" {
		id, key, val, err := parseModuleSet(setKV)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		if err := cfg.SetParam(id, key, val); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 2
		}
		// The Commit identity setting owns these two values once a mode is
		// chosen (brief.LoadModuleConfig derives them from it), so an edit
		// here either writes through to it or is refused. Never a silent
		// revert on the next load.
		if code := onboardSyncCommitIdentity(id+"."+key, &cfg); code != 0 {
			return code
		}
		mutated = true
	}
	if mutated {
		if err := brief.SaveModuleConfig(cfg); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: save module config: %v\n", err)
			return 1
		}
	}

	if preview {
		// Read-only: never scaffold directives.md from a preview.
		prose := ""
		if b, err := os.ReadFile(brief.DirectivesPath()); err == nil {
			prose = string(b)
		}
		for _, sk := range cfg.SkippedFor(prose) {
			fmt.Fprintf(os.Stderr, "commandem: note: module %q skipped: directives.md already has %q\n", sk.ID, "## "+sk.Heading)
		}
		txt := cfg.RenderFor(prose)
		if strings.TrimSpace(txt) == "" {
			fmt.Println("(no modules enabled -- brief propagates only your directives.md prose)")
			return 0
		}
		fmt.Println(txt)
		return 0
	}

	if jsonOut {
		return emitJSON(map[string]any{
			"modules": cfg.States(),
			"path":    brief.ModuleConfigPath(),
		})
	}

	// Human listing.
	fmt.Println("Standard directive modules (propagated by `commandem brief`):")
	fmt.Println()
	for _, s := range cfg.States() {
		mark := "[ ]"
		if s.Enabled {
			mark = "[x]"
		}
		line := fmt.Sprintf("  %s %-15s %s", mark, s.ID, s.Title)
		if len(s.Params) > 0 {
			keys := make([]string, 0, len(s.Params))
			for k := range s.Params {
				keys = append(keys, k)
			}
			sort.Strings(keys) // deterministic order (a map range is randomized)
			var ps []string
			for _, k := range keys {
				v := s.Params[k]
				if strings.TrimSpace(v) == "" {
					v = "(unset)"
				}
				ps = append(ps, k+"="+v)
			}
			line += "  (" + strings.Join(ps, ", ") + ")"
		}
		fmt.Println(line)
	}
	fmt.Println()
	fmt.Println("  Toggle:  commandem onboard --enable|--disable <id>")
	fmt.Println("  Params:  commandem onboard --set privacy.pseudonym=<name>  |  --set finish.tests=local|remote")
	fmt.Println("  Preview: commandem onboard --preview")
	fmt.Println("  A saved config that predates a bundled module leaves it off; a fresh install turns the default set on.")
	if mutated {
		fmt.Println("\n  Saved. Run `commandem brief` to preview, then `commandem brief --apply` to propagate.")
	}
	return 0
}

// parseModuleSet splits "privacy.pseudonym=Scarcrux" into (id, key, val).
func parseModuleSet(s string) (id, key, val string, err error) {
	eq := strings.IndexByte(s, '=')
	if eq < 0 {
		return "", "", "", fmt.Errorf("--set wants <module>.<param>=<value>, got %q", s)
	}
	lhs, val := s[:eq], s[eq+1:]
	dot := strings.IndexByte(lhs, '.')
	if dot < 0 {
		return "", "", "", fmt.Errorf("--set wants <module>.<param>=<value>, got %q", s)
	}
	return strings.ToLower(lhs[:dot]), strings.ToLower(lhs[dot+1:]), val, nil
}
