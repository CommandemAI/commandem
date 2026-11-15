package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/spf13/cobra"
)

// The preview describes stored bytes only. It never resolves model-authored
// file references or guesses execution facts from the plan's prose.
type storedPlanPreview struct {
	Project   string       `json:"project"`
	Task      string       `json:"task"`
	Plan      string       `json:"plan"`
	Revision  string       `json:"revision"`
	Phase     agents.Phase `json:"phase"`
	Agent     string       `json:"agent"`
	Model     string       `json:"model,omitempty"`
	Effort    string       `json:"effort,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
	RunID     string       `json:"run_id,omitempty"`
	Readable  bool         `json:"readable"`
	Reason    string       `json:"reason,omitempty"`
}

func approveDiscard(cmd *cobra.Command, args []string) (bool, int) {
	discard, _ := cmd.Flags().GetBool("discard")
	if !discard {
		for _, flag := range []string{"yes", "json"} {
			if cmd.Flags().Changed(flag) {
				fmt.Fprintf(os.Stderr, "commandem: --%s requires --discard; no plan was executed.\n", flag)
				return true, 2
			}
		}
		return false, 0
	}
	fail := func(message string, code int) (bool, int) {
		fmt.Fprintln(os.Stderr, "commandem: plan discard:", message)
		return true, code
	}
	if os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
		return fail("owner confirmation required; unattended agent and plugin contexts are refused", 1)
	}
	for _, flag := range []string{"all", "run", "context", "force", "in-place", "deny", "reason"} {
		if cmd.Flags().Changed(flag) {
			return fail("cannot combine --discard with --"+flag, 2)
		}
	}
	if len(args) != 1 {
		return fail("requires one project pattern", 2)
	}
	asJSON, _ := cmd.Flags().GetBool("json")
	yes, _ := cmd.Flags().GetBool("yes")
	expected, _ := cmd.Flags().GetString("expect-plan")
	if asJSON && (yes || expected != "") {
		return fail("--json is read-only; cannot combine its preview with --yes or --expect-plan", 2)
	}
	if !asJSON && !yes && !stdinIsInteractive() {
		return fail("requires confirmation on a terminal, or --yes with --expect-plan from the read-only --json preview", 1)
	}
	if !asJSON && yes && expected == "" {
		return fail("--yes requires --expect-plan from the read-only --json preview", 2)
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return true, code
	}
	store, err := agents.LoadStoreReadOnly()
	if err != nil {
		return fail(err.Error(), 1)
	}
	st := store.Get(cfg.Name)
	revision, err := agents.PlanDiscardRevision(st)
	if err != nil {
		return fail(err.Error(), 1)
	}
	if asJSON {
		p := storedPlanPreview{Project: st.Project, Task: st.Task, Plan: st.Plan, Revision: revision, Phase: st.Phase, Agent: st.Agent, Model: st.Model, Effort: st.Effort, CreatedAt: st.CreatedAt, RunID: st.RunID, Readable: strings.TrimSpace(st.Plan) != ""}
		hasReference := false
		_ = agents.ResolveStoredPlan(st.Plan, func(string) ([]byte, error) { hasReference = true; return nil, os.ErrNotExist })
		if hasReference {
			p.Readable = false
			p.Reason = "Stored plan refers to an external plan file; its contents have not been loaded for review."
		} else if !p.Readable {
			p.Reason = "This plan recorded no readable body."
		}
		if err := json.NewEncoder(os.Stdout).Encode(struct {
			Plan storedPlanPreview `json:"plan"`
		}{p}); err != nil {
			return fail("encode preview: "+err.Error(), 1)
		}
		return true, 0
	}
	if !yes {
		expected = revision
		fmt.Fprintf(os.Stderr, "commandem: Discard the stored plan for %s? The request and plan are kept; nothing executes. [y/N] ", cfg.Name)
		if !confirmYes() {
			return fail("cancelled; no plan was changed", 1)
		}
	}
	if err := store.DiscardPlan(cfg.Name, expected); err != nil {
		if errors.Is(err, agents.ErrPlanDiscardRevision) {
			return fail("plan revision changed; preview the current plan before confirming again", 1)
		}
		return fail(err.Error(), 1)
	}
	fmt.Fprintf(os.Stdout, "Discarded the stored plan for %s. The request and plan are kept; nothing executed.\n", cfg.Name)
	return true, 0
}
