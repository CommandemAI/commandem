package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/registry"
)

// cmdManifest reads or edits a project's in-repo commandem.toml convention
// fields. It is the CLI half of the structured convention editor (the app
// form shells to it) and a scriptable surface in its own right:
//
//	commandem manifest <pattern>            human-readable field dump
//	commandem manifest <pattern> --json     the fields as JSON (form load)
//	commandem manifest <pattern> --write     apply a JSON patch from stdin
//
// The write is comment-preserving (registry.WriteManifestFields): only
// changed keys are touched, cleared fields revert to any commented template
// guidance, and a patch that would declare two modes is refused.
func cmdManifest(cmd *cobra.Command, args []string) int {
	if handled, code := draftValidationFromCommand(cmd, args, "manifest"); handled {
		return code
	}
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "commandem: `commandem manifest` requires a project pattern.")
		return 2
	}
	p, code := resolveProject(args[0])
	if p == nil {
		return code
	}
	repo := p.WorkingDir
	jsonOut, _ := cmd.Flags().GetBool("json")
	write, _ := cmd.Flags().GetBool("write")

	if write {
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(repo, p.Name, primary); code != 0 {
			return code
		}
		var patch json.RawMessage
		if err := json.NewDecoder(os.Stdin).Decode(&patch); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: read JSON patch from stdin: %v\n", err)
			return 1
		}
		if err := registry.UpdateManifestFields(repo, func(fields *registry.ManifestFields) error { return applyManifestFieldsPatch(patch, fields) }); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		// Echo the resulting on-disk state so the caller can refresh.
		updated, err := registry.ReadManifestFields(repo)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"manifest": updated})
		}
		fmt.Printf("commandem: updated %s.\n", registry.ManifestPath(repo))
		return 0
	}

	f, err := registry.ReadManifestFields(repo)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v (a manifest needs a commandem.toml -- run `commandem init` in the project)\n", err)
		return 1
	}
	if jsonOut {
		return emitJSON(map[string]any{"manifest": f})
	}

	// Human-readable dump: show the set fields, skip empty ones.
	fmt.Printf("Conventions for %s (%s):\n", f.Name, registry.ManifestPath(repo))
	row := func(label, val string) {
		if strings.TrimSpace(val) != "" {
			fmt.Printf("  %-16s %s\n", label, val)
		}
	}
	mode := "observe-only"
	switch {
	case f.CheckCommand != "":
		mode = "periodic (check_command)"
	case f.ProcessPattern != "":
		mode = "long-running (process_pattern)"
	}
	row("mode", mode)
	row("check_command", f.CheckCommand)
	row("process_pattern", f.ProcessPattern)
	row("log_glob", f.LogGlob)
	row("completion_marker", f.CompletionMarker)
	row("run_command", f.RunCommand)
	row("deploy_command", f.DeployCommand)
	row("links_check", f.LinksCheckCommand)
	row("health_url", f.HealthURL)
	row("agent", f.Agent)
	row("icon_emoji", f.IconEmoji)
	if len(f.Tags) > 0 {
		row("tags", strings.Join(f.Tags, ", "))
	}
	if len(f.PinnedLinks) > 0 {
		row("pinned_links", strings.Join(f.PinnedLinks, ", "))
	}
	if f.CheckIntervalMinutes > 0 {
		row("check_interval", fmt.Sprintf("%d min", f.CheckIntervalMinutes))
	}
	if f.MemLimitMB > 0 {
		row("mem_limit_mb", fmt.Sprintf("%d", f.MemLimitMB))
	}
	if f.BudgetTokensWeek > 0 {
		row("budget_tokens_week", fmt.Sprintf("%d", f.BudgetTokensWeek))
	}
	row("privacy", string(f.Privacy.EffectiveClassification()))
	row("privacy_min", string(f.Privacy.EffectiveMinimumPosture()))
	if len(f.Privacy.RestrictedPaths) > 0 {
		row("restricted", strings.Join(f.Privacy.RestrictedPaths, ", "))
	}
	fmt.Println("\nEdit with the Commandem app form, `commandem manifest <name> --write` (JSON on stdin), or the raw commandem.toml.")
	return 0
}

// A supplied map replaces its prior entries, like the complete conventions
// form did before partial patches. Unmarshal alone merges existing maps, so
// removing a role or window entry would silently keep it active. Omitted
// maps and omitted scalar fields still retain their current values.
func applyManifestFieldsPatch(patch []byte, fields *registry.ManifestFields) error {
	var supplied struct {
		Roles      json.RawMessage `json:"roles"`
		RolesTasks json.RawMessage `json:"roles_tasks"`
		Limits     struct {
			Windows json.RawMessage `json:"windows"`
			Near    struct {
				Thresholds json.RawMessage `json:"thresholds"`
			} `json:"near"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(patch, &supplied); err != nil {
		return err
	}
	if len(supplied.Roles) > 0 {
		fields.Roles = nil
	}
	if len(supplied.RolesTasks) > 0 {
		fields.RolesTasks = nil
	}
	if len(supplied.Limits.Windows) > 0 {
		fields.Limits.Windows = nil
	}
	if len(supplied.Limits.Near.Thresholds) > 0 {
		fields.Limits.Near.Thresholds = nil
	}
	return json.Unmarshal(patch, fields)
}
