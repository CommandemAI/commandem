package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/match"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// This handler renders one authored builtin without loading an agent definition,
// inspecting its report, provisioning gates, or running a command. Ordinary
// main/execute startup still applies; this is not a global no-effects promise.
func cmdAgentsTemplateGate(cmd *cobra.Command, args []string) int {
	unsupported := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case "template-gate", "evidence-path", "json":
			return
		}
		if unsupported == "" {
			unsupported = flag.Name
		}
	})
	if unsupported != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: template gate does not support --%s; stdout-only authored bundle, no handler effects.\n", unsupported)
		return 2
	}
	if len(args) != 1 || !cmd.Flags().Changed("template-gate") || !cmd.Flags().Changed("evidence-path") {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: commandem agents <project> --template-gate deep-researcher --evidence-path RELATIVE [--json] (both flags required; nothing installed or run)")
		return 2
	}
	slug, _ := cmd.Flags().GetString("template-gate")
	if slug != "deep-researcher" {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate requires the exact builtin deep-researcher")
		return 2
	}
	path, _ := cmd.Flags().GetString("evidence-path")
	if err := agentdeftemplates.ValidateDeepResearcherEvidencePath(path); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate requires an explicit bounded, literal project-relative evidence path outside gate machinery; no templates, traversal or glob syntax")
		return 2
	}
	project, code := resolveTemplateGateProject(cmd, args[0])
	if code != 0 {
		return code
	}
	bundle, err := agentdeftemplates.RenderDeepResearcherGateBundle(project, path)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate cannot render the supported authored builtin")
		return 1
	}
	machine, _ := cmd.Flags().GetBool("json")
	if machine {
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"template_gate_bundle": bundle}); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "commandem: cannot write template gate bundle")
			return 1
		}
		return 0
	}
	raw, err := json.MarshalIndent(map[string]any{"template_gate_bundle": bundle}, "", "  ")
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: cannot encode template gate bundle")
		return 1
	}
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Authored builtin gate bundle: unreviewed, not written; no checker or agent was run by this handler.\n%s\n", raw); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: cannot write template gate bundle")
		return 1
	}
	return 0
}

// Registry metadata is this handler's only project-specific file input. Match
// uses the same existing uniqueness primitive as matchProject, but this new
// boundary prints no caller pattern, registry contents or filesystem error.
func resolveTemplateGateProject(cmd *cobra.Command, pattern string) (string, int) {
	root := support.InspectionPath()
	if root == "" {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate cannot resolve registry metadata")
		return "", 1
	}
	configs, invalid, err := registry.LoadFromCollect(filepath.Join(root, "projects"))
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate cannot read registry metadata")
		return "", 1
	}
	if len(invalid) != 0 {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate cannot select from registry with invalid project declarations")
		return "", 1
	}
	projects := registry.ToProjects(configs)
	names := make([]string, len(projects))
	for i := range projects {
		names[i] = projects[i].Name
	}
	index, err := match.Match(pattern, names)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: template gate cannot select exactly one registered project")
		return "", 1
	}
	return projects[index].Name, 0
}
