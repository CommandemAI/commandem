package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/health"
	"github.com/example-org/private-repo/internal/llm"
	"github.com/example-org/private-repo/internal/registry"
)

// cmdRoadmap lists/edits a project's roadmap phases (stored as a managed
// [[phase]] block in its in-repo polaris.toml) and, with --suggest, asks an
// LLM for the next steps given the phases + engineering health. Edits are
// 1-indexed and write back via registry.WritePhases (managed block; the rest of
// the manifest is preserved).
func cmdRoadmap(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "polaris: roadmap needs a <project> pattern.")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	wd := p.WorkingDir
	cfg, err := registry.LoadManifest(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v (a roadmap needs a polaris.toml -- run `polaris init` in the project)\n", err)
		return 1
	}
	phases := cfg.Phases

	jsonOut, _ := cmd.Flags().GetBool("json")
	addTitle, _ := cmd.Flags().GetString("add")
	setIdx, _ := cmd.Flags().GetInt("set")
	rmIdx, _ := cmd.Flags().GetInt("rm")
	moveIdx, _ := cmd.Flags().GetInt("move")
	toIdx, _ := cmd.Flags().GetInt("to")
	status, _ := cmd.Flags().GetString("status")
	note, _ := cmd.Flags().GetString("note")
	title, _ := cmd.Flags().GetString("title")
	suggest, _ := cmd.Flags().GetBool("suggest")
	model, _ := cmd.Flags().GetString("model")

	mutated := false
	switch {
	case addTitle != "":
		phases = append(phases, registry.Phase{Title: addTitle, Status: normStatus(status, "next"), Note: note})
		mutated = true
	case setIdx > 0:
		i := setIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "polaris: no phase %d (have %d).\n", setIdx, len(phases))
			return 1
		}
		if cmd.Flags().Changed("status") {
			phases[i].Status = normStatus(status, phases[i].Status)
		}
		if cmd.Flags().Changed("title") && title != "" {
			phases[i].Title = title
		}
		if cmd.Flags().Changed("note") {
			phases[i].Note = note
		}
		mutated = true
	case rmIdx > 0:
		i := rmIdx - 1
		if i >= len(phases) {
			fmt.Fprintf(os.Stderr, "polaris: no phase %d.\n", rmIdx)
			return 1
		}
		phases = append(phases[:i], phases[i+1:]...)
		mutated = true
	case moveIdx > 0 && toIdx > 0:
		from, to := moveIdx-1, toIdx-1
		if from >= len(phases) || to >= len(phases) {
			fmt.Fprintf(os.Stderr, "polaris: move out of range (have %d phases).\n", len(phases))
			return 1
		}
		phases = movePhase(phases, from, to)
		mutated = true
	}

	if mutated {
		if err := registry.WritePhases(wd, phases); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: write roadmap: %v\n", err)
			return 1
		}
	}

	if suggest {
		return suggestRoadmap(cfg, phases, model)
	}
	if jsonOut {
		return emitJSON(map[string]any{"project": cfg.Name, "phases": phases})
	}

	if len(phases) == 0 {
		fmt.Printf("%s: no roadmap yet. Add a phase:\n  polaris roadmap %q --add \"Phase title\" --status now\n", cfg.Name, cfg.Name)
		return 0
	}
	fmt.Printf("Roadmap for %s:\n", cfg.Name)
	for i, ph := range phases {
		line := fmt.Sprintf("  %d. %s %s", i+1, statusMark(ph.Status), ph.Title)
		if ph.Note != "" {
			line += "  -- " + ph.Note
		}
		fmt.Println(line)
	}
	return 0
}

// movePhase relocates the phase at index from to index to, shifting the others,
// and returns the reordered slice. Both indices must be in range (the caller
// bounds-checks). Extracted from cmdRoadmap so the index math is unit-tested.
func movePhase(phases []registry.Phase, from, to int) []registry.Phase {
	ph := phases[from]
	phases = append(phases[:from], phases[from+1:]...)
	rest := append([]registry.Phase{ph}, phases[to:]...)
	return append(phases[:to], rest...)
}

func normStatus(s, fallback string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, v := range registry.PhaseStatuses {
		if s == v {
			return s
		}
	}
	return fallback
}

func statusMark(s string) string {
	switch s {
	case "done":
		return "[x] done "
	case "now":
		return "[>] NOW  "
	case "next":
		return "[ ] next "
	default:
		return "[ ] later"
	}
}

// suggestRoadmap asks the LLM for prioritized next steps given the roadmap +
// the project's engineering-health checks (best-practices-aware).
func suggestRoadmap(cfg registry.ProjectConfig, phases []registry.Phase, model string) int {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("You are advising on the next steps for the coding project %q.\n\n", cfg.Name))
	if len(phases) > 0 {
		sb.WriteString("Roadmap phases (status = done|now|next|later):\n")
		for _, ph := range phases {
			sb.WriteString(fmt.Sprintf("- [%s] %s", ph.Status, ph.Title))
			if ph.Note != "" {
				sb.WriteString(" -- " + ph.Note)
			}
			sb.WriteString("\n")
		}
	} else {
		sb.WriteString("No roadmap phases defined yet.\n")
	}
	hp := health.RunProjectChecks(cfg)
	sb.WriteString(fmt.Sprintf("\nEngineering health (%d/%d checks passing):\n", hp.Passed, hp.Total))
	for _, r := range hp.Checks {
		sb.WriteString(fmt.Sprintf("- %s: %s -- %s\n", r.Name, r.Status, r.Message))
	}
	sb.WriteString("\nWrite 3-5 concrete, prioritized next steps in markdown (under ~200 words). " +
		"Be OPINIONATED about best practices: finishing the 'now' phase, the highest-value 'next' work, " +
		"and the biggest engineering-health gaps (tests, coverage, linting, pre-commit, trunk-based). " +
		"Be specific to this project; skip generic advice.\n")

	provider, err := llm.Resolve(model)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: %v\n", err)
		return 1
	}
	if !provider.Available() {
		fmt.Fprintf(os.Stderr, "polaris: the %s provider isn't available (configure its CLI/credentials, or pass --model).\n", provider.Name())
		return 1
	}
	out, err := provider.Query(sb.String(), 900)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: suggest failed: %v\n", err)
		return 1
	}
	fmt.Println(strings.TrimSpace(out))
	return 0
}
