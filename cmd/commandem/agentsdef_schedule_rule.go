package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// TOML is the sole rule representation. These fields describe this transform;
// they never assert the state of a live trigger, agent or hosted schedule.
type agentScheduleRuleDraft struct {
	SchemaVersion int      `json:"schema_version"`
	Slug          string   `json:"slug"`
	Project       string   `json:"project"`
	ScheduleMode  string   `json:"schedule_mode"`
	TOML          string   `json:"toml"`
	Status        string   `json:"status"`
	Installed     string   `json:"installed"`
	Armed         string   `json:"armed"`
	Readiness     string   `json:"readiness"`
	Limits        []string `json:"limits"`
	NextStep      string   `json:"next_step"`
}

type agentScheduleRuleDraftEnvelope struct {
	Draft agentScheduleRuleDraft `json:"schedule_rule_draft"`
}

// This new transform does not extend the tolerance of existing readers into
// interpreting a future schedule. Validation and the unchanged renderer are
// pure: neither looks up current trigger state or executes a scheduled task.
func renderAgentScheduleRuleDraft(def agentdef.Definition, project string) (agentScheduleRuleDraft, error) {
	if def.Version > agentdef.CurrentVersion {
		return agentScheduleRuleDraft{}, errors.New("schedule-rule export refuses an unsupported definition version")
	}
	if err := agentdef.Validate(def); err != nil {
		return agentScheduleRuleDraft{}, errors.New("schedule-rule export definition is invalid")
	}
	if !utf8.ValidString(project) || strings.TrimSpace(project) == "" {
		return agentScheduleRuleDraft{}, errors.New("schedule-rule export requires a project label")
	}
	data, rule, err := agentdef.RenderSchedule(def, project)
	if err != nil {
		return agentScheduleRuleDraft{}, errors.New("schedule-rule export requires a valid stage-only schedule")
	}
	return agentScheduleRuleDraft{
		SchemaVersion: 1,
		Slug:          def.Slug,
		Project:       rule.Project,
		ScheduleMode:  def.Properties.Schedule.Mode,
		TOML:          string(data),
		Status:        "unreviewed_draft_not_written",
		Installed:     "NOT_CHECKED",
		Armed:         "NOT_CHECKED",
		Readiness:     "NOT_CHECKED",
		Limits: []string{
			"Stdout-only draft; no files saved, triggers installed, schedule armed, or task enqueued by this handler.",
			"The project field uses the existing case-insensitive name-substring trigger matcher; it is not an exact-project execution guarantee.",
			"The task/profile fields do not bind execution to this agent definition or prove model availability or policy readiness.",
			"Existing trigger state, adoption, arming and hosted scheduling were not checked.",
			"Saving a trigger can activate existing schedule processing; this draft is not approval to adopt it.",
			"Ordinary CLI startup still applies; no whole-process no-write guarantee.",
		},
		NextStep: "Review the proposal and separately decide whether and how to adopt it; this export is not approval, installation or arming.",
	}, nil
}

// Future dispatch belongs after existing findings/template-gate/outcome-gate
// selectors and before templates/validate/compile/import/export/create. This
// handler repeats presence-based admission for direct in-process callers.
func cmdAgentsScheduleRuleExport(cmd *cobra.Command, args []string) int {
	unsupported := ""
	cmd.Flags().Visit(func(flag *pflag.Flag) {
		switch flag.Name {
		case "export", "to", "json":
			return
		}
		if unsupported == "" {
			unsupported = flag.Name
		}
	})
	if unsupported != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "commandem: schedule-rule export does not support --%s; stdout-only unreviewed draft.\n", unsupported)
		return 2
	}
	name, _ := cmd.Flags().GetString("export")
	to, _ := cmd.Flags().GetString("to")
	slug := agentdef.NormalizeSlug(name)
	if !cmd.Flags().Changed("export") || to != "schedule-rule" || len(args) != 1 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(name) == "" || !agentdef.IsSlug(slug) {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: usage: commandem agents <project> --export <name> --to schedule-rule [--json] (one project and a nonempty export name required; nothing installed or armed)")
		return 2
	}

	// The existing resolver retains its normal project-pattern semantics and
	// diagnostics. New definition-load/render failures below expose no source
	// contents or filesystem paths. Ordinary CLI startup remains inherited.
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	doc, err := agentdef.OpenProject(hit.WorkingDir).LoadProject(slug)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: schedule-rule export cannot load the agent definition")
		return 1
	}
	draft, err := renderAgentScheduleRuleDraft(doc.Definition, hit.Name)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem:", err.Error())
		return 1
	}
	if machine, _ := cmd.Flags().GetBool("json"); machine {
		if err := json.NewEncoder(cmd.OutOrStdout()).Encode(agentScheduleRuleDraftEnvelope{Draft: draft}); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "commandem: cannot write schedule-rule draft")
			return 1
		}
		return 0
	}

	var text strings.Builder
	fmt.Fprintf(&text, "Schedule rule draft for %q in %q\n  status: %s\n  schedule mode: %q\n  installed: %s\n  armed: %s\n  readiness: %s\n", draft.Slug, draft.Project, draft.Status, draft.ScheduleMode, draft.Installed, draft.Armed, draft.Readiness)
	for _, limit := range draft.Limits {
		fmt.Fprintf(&text, "  limit: %s\n", limit)
	}
	fmt.Fprintf(&text, "  next: %s\n\n", draft.NextStep)
	text.WriteString(draft.TOML)
	if _, err := fmt.Fprint(cmd.OutOrStdout(), text.String()); err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "commandem: cannot write schedule-rule draft")
		return 1
	}
	return 0
}
