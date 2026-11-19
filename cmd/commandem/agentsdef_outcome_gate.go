package main

import (
	"encoding/json"
	"fmt"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This stdout-only transform renders the existing manual-review skeleton. It
// neither inspects nor provisions the declared path, and never promotes trust.
type agentOutcomeGateDraft struct {
	Slug     string          `json:"slug"`
	Project  string          `json:"project"`
	Path     string          `json:"path"`
	Status   string          `json:"status"`
	Draft    json.RawMessage `json:"draft"`
	NextStep string          `json:"next_step"`
}

func renderAgentOutcomeGateDraft(def agentdef.Definition, project string) (agentOutcomeGateDraft, error) {
	// Older readers/compilers remain tolerant; this new transform must not
	// silently interpret a future definition's outcome policy.
	if def.Version > agentdef.CurrentVersion {
		return agentOutcomeGateDraft{}, fmt.Errorf("outcome-gate export: definition version %d exceeds supported version %d", def.Version, agentdef.CurrentVersion)
	}
	data, path, err := agentdef.RenderOutcomeGate(def, project)
	if err != nil {
		return agentOutcomeGateDraft{}, err
	}
	return agentOutcomeGateDraft{Slug: def.Slug, Project: project, Path: path,
		Status: "unreviewed_draft_not_written", Draft: json.RawMessage(data),
		NextStep: "Manually save and author the draft, review its claims and controls, then preflight it; this manual-only skeleton is not approved or ready to run."}, nil
}

func cmdAgentsOutcomeGateExport(cmd *cobra.Command, args []string) int {
	// Check PRESENCE, not values: --deploy=false and --output= still select
	// unsupported operations. Admission precedes lookup, load and rendering.
	var unsupported string
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if f.Name != "export" && f.Name != "to" && f.Name != "json" && unsupported == "" {
			unsupported = f.Name
		}
	})
	if unsupported != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: outcome-gate export does not support --%s; stdout-only manual draft, no effects.\n", unsupported)
		return 2
	}
	name, _ := cmd.Flags().GetString("export")
	if name == "" || len(args) != 1 {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: commandem agents <project> --export <name> --to outcome-gate [--json] (exactly one project and a nonempty export name required)")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	doc, err := agentdef.OpenProject(hit.WorkingDir).LoadProject(agentdef.NormalizeSlug(name))
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %v\n", err)
		return 1
	}
	draft, err := renderAgentOutcomeGateDraft(doc.Definition, hit.Name)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: %v\n", err)
		return 1
	}
	if machine, _ := cmd.Flags().GetBool("json"); machine {
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"outcome_gate": draft}); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "commandem: encode outcome-gate draft: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Outcome gate for %q in %q: unreviewed draft, not written (declared path %q).\n%s\nUse --json to print the exact manual-review contract.\n", draft.Slug, draft.Project, draft.Path, draft.NextStep)
	}
	return 0
}
