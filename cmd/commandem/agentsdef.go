package main

// Agent Builder CLI modes (the agent builder design note (internal) section 6.1 + the A4
// row in section 8): `commandem agents` grows new mode flags on top of the
// existing .claude/agents/*.md listing/rename/create/edit/delete surface
// (cmd/commandem/agents.go, left byte-identical). cmdAgentsDispatch is the
// new entry point cobracmd.go wires in place of cmdAgents: it intercepts the
// new modes (--templates/--validate/--compile/--check/--import/--export/
// --convert, and --create combined with --template) and falls through to
// the original, unmodified cmdAgents for everything else -- so the existing
// listing/rename/create(no template)/edit/delete paths, and their golden
// output, are untouched.
//
// Design corrections recorded here (CLAUDE.md: "If a design fact turns out
// false against reality... follow reality and record the correction"):
//   - The design's flag name for a new definition's output encoding is
//     "--format"; TestFlagNamingConventions refuses any flag literally named
//     "format" project-wide ("machine output is always --json, never
//     --format"). This ships as --encoding instead; same meaning, same
//     default (the agent_format preference).
//   - "--compile [<name>]" and "--check [<name>]" are documented with an
//     optional name. This ships --compile <name> required (pflag has no
//     clean optional-value string flag, and every other identifier-bearing
//     mode on this verb -- --edit/--delete/--rename/--show -- already uses
//     "the flag's value IS the identifier"). --check stays a bare bool and
//     audits every definition in the project (there was no single name to
//     make optional).
//   - Self-gate scope is the union of the design's enumerated list
//     (--compile --apply, --import --apply, --deploy, --create) and the
//     coordinator's brief (--apply/--create/--convert): this ships gating
//     --compile --apply, --create --template, --convert, and --import
//     --apply. --deploy is M3's verb, not added here.
//   - --convert uses agentdef.Convert (no schema-ref header), matching
//     EncodeWithSchemaRef's own doc comment, which lists --create/--import/
//     template-instantiation as its callers and deliberately excludes
//     --convert.
//   - A Managed import from stdin ("-") has no file extension to detect a
//     wire encoding from. Rather than add a second format-selecting flag,
//     the source bytes are sniffed (a '{' first non-whitespace byte is
//     JSON, else YAML) -- Managed Agents' own two wire shapes are
//     distinguishable this way, and a file with a real .json/.yaml/.yml
//     extension still resolves by extension first.
//   - --validate's "gate validation" is a light, side-effect-free parse of
//     the referenced gate contract (gatecontract.DecodeContract) -- it
//     reports whether the file exists and is a well-formed contract. It
//     does not run `gate preflight`/`gate resolve`, which execute declared
//     shell controls; a read-only validate command must not do that.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/compile"
	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// agentsModeFlag describes one of the `agents` verb's top-level, mutually
// exclusive MODES: a flag whose presence (string: non-empty; bool: true --
// exactly the test each mode's own dispatch branch below already uses to
// decide "was I asked for") selects one whole action for the invocation.
type agentsModeFlag struct {
	name   string
	isBool bool
}

// agentsModes is the full mode-flag inventory, ONE table rather than
// scattered ifs, in the SAME order the flags are declared on the command
// (cobracmd.go's `agents` leaf) -- which is also the order a conflict names
// the first offender in, so "--source and --export" (source declared
// before export) rather than an arbitrary or alphabetical pairing.
//
// --check-findings and --template-gate are deliberately NOT listed: both
// dispatch to their own handler unconditionally on mere flag PRESENCE
// (cmdAgentsDispatch below, and for --check-findings the even-earlier
// tryAgentFindingsCheck fast path in main()/execute()), and each of those
// handlers already Visits every OTHER changed flag and refuses it with its
// own precise, pinned wording (agentsdef_findings.go, agentsdef_template_gate.go).
// Listing them here would be dead code at best (dispatch already returned
// by the time this table runs) and would race those pinned diagnostics at
// worst. The same holds for `--export --to outcome-gate` and `--export --to
// schedule-rule`: those two sub-targets are dispatched, and Visit-protected,
// before this table ever runs (see cmdAgentsDispatch's ordering) -- a plain
// `--export ... --to managed-agents` (or any other --to) is what reaches
// this table as the generic "export" mode.
//
// --template, --evidence-path, and --to are modifiers, never modes: --template
// only ever qualifies --create (cmdAgentsCreateFromTemplate); --evidence-path
// only ever qualifies --template-gate; --to is required by both --rename
// (the new name) and --export (the target), but never selects a mode on its
// own.
var agentsModes = []agentsModeFlag{
	{name: "rename"},
	{name: "show"},
	{name: "create"},
	{name: "edit"},
	{name: "delete"},
	{name: "templates", isBool: true},
	{name: "validate"},
	{name: "source"},
	{name: "compile"},
	{name: "check", isBool: true},
	{name: "import"},
	{name: "export"},
	{name: "convert"},
	{name: "check-name"},
	{name: "set"},
}

// agentsSelectedModes returns the flag names, in agentsModes order, of every
// mode actually selected per its OWN existing selection rule (a bool flag
// true, or a string flag non-empty) -- this adds no new "is this mode on"
// test, it only centralizes the ones that already existed, scattered, in
// cmdAgentsDispatch and cmdAgents.
func agentsSelectedModes(cmd *cobra.Command) []string {
	var selected []string
	for _, m := range agentsModes {
		if m.isBool {
			if on, _ := cmd.Flags().GetBool(m.name); on {
				selected = append(selected, m.name)
			}
			continue
		}
		if v, _ := cmd.Flags().GetString(m.name); v != "" {
			selected = append(selected, m.name)
		}
	}
	return selected
}

// agentsModeConflict reports the first two agentsModes entries simultaneously
// selected, if any. TRIGGER/EVIDENCE (coordinator probe, 2026-10-21):
// `agents <project> --source x --export y --to managed-agents` silently ran
// only --source, and `--validate y --compile y` silently ran only
// --validate -- cmdAgentsDispatch picked whichever mode flag its first
// matching `if` happened to see, exit 0, no warning. MECHANISM: each mode
// branch tested only its OWN flag, never the others. FIX: one admission
// gate, checked before any mode branch runs, refusing two-or-more with a
// usage error naming the conflicting pair -- the precedent already proven
// by the schedule-rule/outcome-gate/template-gate/check-findings handlers'
// own Visit-based refusals (agentsdef_schedule_rule.go et al.), generalized
// here for the modes that had no such guard.
func agentsModeConflict(cmd *cobra.Command) (first, second string, conflict bool) {
	selected := agentsSelectedModes(cmd)
	if len(selected) < 2 {
		return "", "", false
	}
	return selected[0], selected[1], true
}

// cmdAgentsDispatch is what cobracmd.go now registers for the `agents` verb.
// It owns only the NEW Agent Builder modes; every other combination of flags
// (including a bare --create with no --template) delegates to the original
// cmdAgents in agents.go, unchanged.
func cmdAgentsDispatch(cmd *cobra.Command, args []string) int {
	if cmd.Flags().Changed("check-findings") {
		return cmdAgentsFindingsCheck(cmd, args)
	}
	if cmd.Flags().Changed("template-gate") || cmd.Flags().Changed("evidence-path") {
		return cmdAgentsTemplateGate(cmd, args)
	}
	if to, _ := cmd.Flags().GetString("to"); cmd.Flags().Changed("export") && to == "outcome-gate" {
		return cmdAgentsOutcomeGateExport(cmd, args)
	}
	if to, _ := cmd.Flags().GetString("to"); cmd.Flags().Changed("export") && to == "schedule-rule" {
		return cmdAgentsScheduleRuleExport(cmd, args)
	}
	if first, second, conflict := agentsModeConflict(cmd); conflict {
		fmt.Fprintf(os.Stderr, "commandem: --%s and --%s are separate modes; run them one at a time.\n", first, second)
		return 2
	}
	if on, _ := cmd.Flags().GetBool("templates"); on {
		return cmdAgentsTemplates(cmd)
	}
	if name, _ := cmd.Flags().GetString("validate"); name != "" {
		return cmdAgentsValidate(cmd, args, name)
	}
	if name, _ := cmd.Flags().GetString("source"); name != "" {
		return cmdAgentsSource(cmd, args, name)
	}
	if name, _ := cmd.Flags().GetString("compile"); name != "" {
		return cmdAgentsCompile(cmd, args, name)
	}
	if on, _ := cmd.Flags().GetBool("check"); on {
		return cmdAgentsCheck(cmd, args)
	}
	if source, _ := cmd.Flags().GetString("import"); source != "" {
		return cmdAgentsImport(cmd, args, source)
	}
	if name, _ := cmd.Flags().GetString("export"); name != "" {
		return cmdAgentsExport(cmd, args, name)
	}
	if name, _ := cmd.Flags().GetString("convert"); name != "" {
		return cmdAgentsConvert(cmd, args, name)
	}
	if name, _ := cmd.Flags().GetString("check-name"); name != "" {
		return cmdAgentsCheckName(cmd, args, name)
	}
	if name, _ := cmd.Flags().GetString("set"); name != "" {
		return cmdAgentsSet(cmd, args, name)
	}
	if createName, _ := cmd.Flags().GetString("create"); createName != "" {
		if templateSlug, _ := cmd.Flags().GetString("template"); templateSlug != "" {
			return cmdAgentsCreateFromTemplate(cmd, args, createName, templateSlug)
		}
	}
	return cmdAgents(cmd, args)
}

// agentDefSelfGateRefused mirrors agentSelfGate's pattern (cmd/commandem/
// plugin.go) for the Agent Builder's own write operations: refused both
// inside an unattended run (COMMANDEM_AGENT_RUN=1) and inside a
// plugin-invoked commandem (COMMANDEM_PLUGIN=1). Best-effort, in the same
// honesty class as agentSelfGate/pluginFleetGate (the env is strippable);
// it raises the floor, it does not wall off a determined agent.
func agentDefSelfGateRefused(action string) bool {
	if os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1" {
		fmt.Fprintf(os.Stderr, "commandem: `agents %s` is refused inside an unattended agent run -- a run may not author or widen its own agent definitions. Run it yourself.\n", action)
		return true
	}
	return false
}

// resolveAgentDefProject is the shared project-pattern lookup every new mode
// needs, sharing matchProject's exact/prefix/substring resolution and error
// reporting (cmd/commandem/resolve.go) with every other pattern verb.
func resolveAgentDefProject(pattern string) (*project.Project, int) {
	projects, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return nil, 1
	}
	hit := matchProject(pattern, registry.ToProjects(projects))
	if hit == nil {
		return nil, 1
	}
	return hit, 0
}

// writeAgentDefFile is the one write path every new mode's file output goes
// through: parent directories created, GuardTestWrite's real-support-dir
// trip wire (harmless here since these paths are always inside a project's
// working_dir, never the commandem support dir, but cheap and consistent
// with agentdef's own writers), then store.WriteAtomic (fsync + tmp+rename).
func writeAgentDefFile(path string, data []byte) error {
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return store.WriteAtomic(path, data, 0o644)
}

// resolveAgentCreateEncoding picks the encoding a brand-new definition is
// saved in: an explicit --encoding, else the agent_format preference
// (default toml), per section 1.1 ("only a new definition picks a format").
func resolveAgentCreateEncoding(explicit string) (agentdef.Format, error) {
	if explicit != "" {
		return agentdef.ParseFormatName(explicit)
	}
	prefs, err := support.LoadPreferences()
	if err != nil {
		return agentdef.FormatTOML, nil
	}
	return agentdef.ParseFormatName(prefs.AgentFormatOr("toml"))
}

func agentDefFileExt(f agentdef.Format) string {
	switch f {
	case agentdef.FormatYAML:
		return ".yaml"
	case agentdef.FormatJSON:
		return ".json"
	default:
		return ".toml"
	}
}

// sniffManagedFormat distinguishes a Managed Agents JSON body from a Console
// YAML one when there is no file extension to go by (stdin, or an
// unrecognized extension): JSON's only valid top-level start is an object,
// so a '{' first non-whitespace byte is conclusive; anything else is
// treated as YAML, Managed's other documented wire shape.
func sniffManagedFormat(data []byte) agentdef.Format {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		return agentdef.FormatJSON
	}
	return agentdef.FormatYAML
}

// listProjectAgentSlugs enumerates every recognized agent-definition slug
// directly under dir (.commandem/agents), deduping a slug that resolves via
// more than one recognized extension (ResolveSource is the single-slug,
// ambiguity-refusing version of this; --check needs the whole set instead,
// so an ambiguous pair is silently SKIPPED here rather than aborting the
// whole audit -- each slug's own LoadProject call, in the caller, still
// surfaces that ambiguity individually when it is reached).
func listProjectAgentSlugs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var slugs []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if _, err := agentdef.DetectFormat(e.Name()); err != nil {
			continue
		}
		slug := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		if !agentdef.IsSlug(slug) || seen[slug] {
			continue
		}
		seen[slug] = true
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	return slugs, nil
}

// --- --templates ----------------------------------------------------------

type agentTemplateSummary struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Engine      string `json:"engine,omitempty"`
	// PersonaRole is the declared team role (persona.role), "" when none.
	PersonaRole string `json:"persona_role,omitempty"`
	// PersonaLoadout is the optional persona.loadout default, "" when none.
	PersonaLoadout string `json:"persona_loadout,omitempty"`
	HasOutcome     bool   `json:"has_outcome,omitempty"`
	HasSchedule    bool   `json:"has_schedule,omitempty"`
	HasArtifact    bool   `json:"has_artifact,omitempty"`
}

func cmdAgentsTemplates(cmd *cobra.Command) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	tstore := agentdeftemplates.Store()
	slugs, err := tstore.ListTemplates()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: list agent templates: %v\n", err)
		return 1
	}
	rows := make([]agentTemplateSummary, 0, len(slugs))
	for _, slug := range slugs {
		doc, err := tstore.LoadTemplate(slug)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: load template %s: %v\n", slug, err)
			return 1
		}
		d := doc.Definition
		rows = append(rows, agentTemplateSummary{
			Slug: d.Slug, Name: d.Name, Description: d.Description,
			Engine:         string(d.Routing.Engine),
			PersonaRole:    string(agentdef.PersonaRoleOf(d)),
			PersonaLoadout: agentdef.PersonaLoadoutOf(d),
			HasOutcome:     d.Properties.Outcome != nil,
			HasSchedule:    d.Properties.Schedule != nil,
			HasArtifact:    d.Properties.Artifact != nil,
		})
	}
	if asJSON {
		return emitJSON(map[string]any{"templates": rows})
	}
	if len(rows) == 0 {
		fmt.Println("(no built-in agent templates)")
		return 0
	}
	for _, r := range rows {
		if r.PersonaRole != "" {
			fmt.Printf("%-22s %s [%s]\n", r.Slug, r.Name, r.PersonaRole)
		} else {
			fmt.Printf("%-22s %s\n", r.Slug, r.Name)
		}
		if r.Description != "" {
			fmt.Printf("  %s\n", oneLine(r.Description))
		}
	}
	return 0
}

// --- --validate -------------------------------------------------------

type agentGateResult struct {
	Path   string `json:"path"`
	Valid  bool   `json:"valid"`
	Error  string `json:"error,omitempty"`
	Claims int    `json:"claims,omitempty"`
	// Missing (additive): the declared gate file does not exist yet. Not an
	// error; see agentValidateResult.OutcomeCheck.
	Missing bool `json:"missing,omitempty"`
}

// Outcome-check states for `agents --validate --json` (contract/vocab.json
// `agentdef_outcome_check_states`, mirrored by Swift's AgentDefOutcomeCheckVocab).
const (
	outcomeCheckNone     = "none"
	outcomeCheckReady    = "ready"
	outcomeCheckNotSetUp = "not_set_up"
	outcomeCheckInvalid  = "invalid"
)

type agentValidateResult struct {
	Slug  string           `json:"slug"`
	Valid bool             `json:"valid"`
	Error string           `json:"error,omitempty"`
	Gate  *agentGateResult `json:"gate,omitempty"`
	// OutcomeCheck (additive): "none" (no outcome gate declared), "ready"
	// (the declared gate file parses), "not_set_up" (declared but the file
	// does not exist yet: non-fatal, Valid stays true) or "invalid" (the file
	// exists but is not a valid contract).
	OutcomeCheck string `json:"outcome_check,omitempty"`
	// NextStep (additive): the command that sets up a not_set_up outcome check.
	NextStep string `json:"next_step,omitempty"`
}

// validateAgentGate is a read-only parse of the referenced gate contract
// (gatecontract.DecodeContract): it never runs `gate preflight`/`resolve`,
// which execute the contract's declared shell controls -- a validate
// command must stay side-effect-free.
func validateAgentGate(workingDir, gatePath string) agentGateResult {
	result := agentGateResult{Path: gatePath}
	data, err := os.ReadFile(filepath.Join(workingDir, gatePath))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			result.Missing = true
			return result
		}
		result.Error = err.Error()
		return result
	}
	contract, err := gatecontract.DecodeContract(data)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.Valid = true
	result.Claims = len(contract.Claims)
	return result
}

// --- --source ---------------------------------------------------------

// agentSourceResult is the Raw-toggle backend (Agent Builder U2,
// the agent builder design note (internal) section 6.2's "Raw shows the canonical TOML
// in CommandemSourceEditor"): the EXACT stored bytes of one commandem.agent
// v1 definition, whichever of the three encodings it is actually saved in
// (agentdef.Document.Data, never a re-encode -- a typed re-encode is not
// the file on disk, per store.go's own doc comment on Document). Read-only;
// this mode writes nothing. The Swift side never parses this text -- it
// only displays it, exactly the way `commandem config --show` already lets
// the Config tab display a raw file without the app re-implementing a TOML/
// JSON/YAML reader of its own.
type agentSourceResult struct {
	Slug   string `json:"slug"`
	Path   string `json:"path"`
	Format string `json:"format"`
	Data   string `json:"data"`
	// Fields (additive, round 2): the editor's view of the definition, so the
	// app never parses TOML/YAML/JSON itself. Keys are the same dotted names
	// `--set` accepts.
	Fields *agentEditFields `json:"fields,omitempty"`
}

// agentEditFields is the editable projection of a definition. Every
// `--set`-able key is present (empty when unset), so the form can tell "unset"
// from "missing"; MCPServers is read-only context (the editor does not change
// them).
type agentEditFields struct {
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	System         string         `json:"system"`
	ModelID        string         `json:"model.id"`
	ModelEffort    string         `json:"model.effort"`
	RoutingEngine  string         `json:"routing.engine"`
	RoutingRole    string         `json:"routing.role"`
	PersonaRole    string         `json:"persona.role"`
	ToolsAllow     []string       `json:"tools.allow"`
	PermissionMode string         `json:"permissions.mode"`
	AllowWeb       bool           `json:"permissions.allow_web"`
	OutcomeGoal    string         `json:"properties.outcome.goal"`
	OutcomeGate    string         `json:"properties.outcome.gate"`
	ScheduleCron   string         `json:"properties.schedule.cron"`
	ScheduleMode   string         `json:"properties.schedule.mode"`
	MCPServers     []agentEditMCP `json:"mcp_servers"`
	Managed        bool           `json:"imported_from_managed,omitempty"`
}

type agentEditMCP struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	URL       string `json:"url,omitempty"`
	Commandem bool   `json:"commandem,omitempty"`
}

func editFieldsOf(def agentdef.Definition) *agentEditFields {
	f := &agentEditFields{
		Name: def.Name, Description: def.Description, System: def.System,
		ModelID: def.Model.ID, ModelEffort: def.Model.Effort,
		RoutingEngine: string(def.Routing.Engine), RoutingRole: def.Routing.Role,
		ToolsAllow:     append([]string{}, def.Tools.Allow...),
		PermissionMode: string(def.Permissions.Mode), AllowWeb: def.Permissions.AllowWeb,
		MCPServers: []agentEditMCP{}, Managed: def.Managed.Raw != "",
	}
	if def.Persona != nil {
		f.PersonaRole = string(def.Persona.Role)
	}
	if o := def.Properties.Outcome; o != nil {
		f.OutcomeGoal, f.OutcomeGate = o.Goal, o.Gate
	}
	if sc := def.Properties.Schedule; sc != nil {
		f.ScheduleCron, f.ScheduleMode = sc.Cron, sc.Mode
	}
	for _, m := range def.MCPServers {
		f.MCPServers = append(f.MCPServers, agentEditMCP{Name: m.Name, Type: m.Type, URL: m.URL, Commandem: m.Commandem})
	}
	return f
}

func cmdAgentsSource(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --source <name> [--json]")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	format, err := agentdef.DetectFormat(doc.Path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// agentdef.OpenProject canonicalizes its dir via EvalSymlinks (store.go),
	// so doc.Path is the SYMLINK-RESOLVED path; hit.WorkingDir from the
	// registry is not guaranteed to be (e.g. macOS's /var -> /private/var).
	// Canonicalize the same way before the relative-path math, or a project
	// under a symlinked parent gets a path climbing back out through "..".
	root := hit.WorkingDir
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	path := doc.Path
	if rel, err := filepath.Rel(root, doc.Path); err == nil {
		path = rel
	}
	result := agentSourceResult{Slug: slug, Path: path, Format: string(format), Data: string(doc.Data), Fields: editFieldsOf(doc.Definition)}
	if asJSON {
		return emitJSON(map[string]any{"source": result})
	}
	os.Stdout.Write(doc.Data)
	return 0
}

// evaluateAgentDefinition is the shared verdict for a definition that already
// parsed and passed schema + fleet policy: it adds the outcome-check state.
// `--validate` runs it over the saved file; `--set` runs it over the
// would-be result of an edit, so an unsaved draft is judged by the same code.
func evaluateAgentDefinition(hit *project.Project, slug string, def agentdef.Definition) agentValidateResult {
	result := agentValidateResult{Slug: slug, Valid: true, OutcomeCheck: outcomeCheckNone}
	if o := def.Properties.Outcome; o != nil && o.Gate != "" {
		gateResult := validateAgentGate(hit.WorkingDir, o.Gate)
		result.Gate = &gateResult
		switch {
		case gateResult.Valid:
			result.OutcomeCheck = outcomeCheckReady
		case gateResult.Missing:
			result.OutcomeCheck = outcomeCheckNotSetUp
			result.NextStep = fmt.Sprintf("commandem agents %s --export %s --to outcome-gate", hit.Name, slug)
		default:
			result.OutcomeCheck = outcomeCheckInvalid
			result.Valid = false
		}
	}
	return result
}

func cmdAgentsValidate(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --validate <name> [--json]")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	result := agentValidateResult{Slug: slug}
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		result.Error = err.Error()
	} else {
		result = evaluateAgentDefinition(hit, slug, doc.Definition)
	}
	if asJSON {
		if code := emitJSON(map[string]any{"validate": result}); code != 0 {
			return code
		}
		if result.Valid {
			return 0
		}
		return 1
	}
	if result.Valid {
		if result.OutcomeCheck == outcomeCheckNotSetUp {
			fmt.Printf("%s: valid (outcome check not set up yet). Next step: %s (prints a draft to review).\n", slug, result.NextStep)
			return 0
		}
		fmt.Printf("%s: valid\n", slug)
		return 0
	}
	if result.Error != "" {
		fmt.Printf("%s: invalid: %s\n", slug, result.Error)
	} else if result.Gate != nil {
		fmt.Printf("%s: invalid: outcome gate %s: %s\n", slug, result.Gate.Path, result.Gate.Error)
	}
	return 1
}

// --- --compile ----------------------------------------------------------

type agentCompileWarning struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

type agentCompileFile struct {
	Path       string `json:"path"`
	Status     string `json:"status"`
	MarkerHash string `json:"marker_hash,omitempty"`
	Written    bool   `json:"written,omitempty"`
	Refused    bool   `json:"refused,omitempty"`
}

type agentCompileTarget struct {
	Target   string                `json:"target"`
	Files    []agentCompileFile    `json:"files,omitempty"`
	Warnings []agentCompileWarning `json:"warnings,omitempty"`
	// Skipped (additive): the agent is incompatible with this engine, so
	// nothing was compiled for it; SkipReason is the plain-language why.
	Skipped    bool   `json:"skipped,omitempty"`
	SkipReason string `json:"skip_reason,omitempty"`
}

type agentCompileResult struct {
	Slug                string                    `json:"slug"`
	Applied             bool                      `json:"applied"`
	Targets             []agentCompileTarget      `json:"targets"`
	PropertyDisclosures []agentPropertyDisclosure `json:"property_disclosures,omitempty"`
}

func parseCompileEngines(raw string) ([]agentdef.CompileTarget, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "all" {
		return nil, nil
	}
	all := compile.EngineTargets()
	var targets []agentdef.CompileTarget
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		t := agentdef.CompileTarget(part)
		ok := false
		for _, et := range all {
			if et == t {
				ok = true
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("unknown --engine %q (want claude, codex, gemini, antigravity, local, or all)", part)
		}
		targets = append(targets, t)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("--engine must name at least one engine")
	}
	return targets, nil
}

func cmdAgentsCompile(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	force, _ := cmd.Flags().GetBool("force")
	engineRaw, _ := cmd.Flags().GetString("engine")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --compile <name> [--engine claude,codex,...|all] [--apply] [--force] [--json]")
		return 2
	}
	targets, err := parseCompileEngines(engineRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	if apply && agentDefSelfGateRefused("--compile --apply") {
		return 1
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// "all" (no explicit list) compiles every compatible engine and reports
	// each incompatible one as a skip; an explicitly requested engine that
	// cannot work is an error, in plain words.
	var plans []compile.Plan
	var skips []compile.Skip
	if len(targets) == 0 {
		plans, skips, err = compile.CompileTolerant(doc.Definition, nil, hit.WorkingDir)
	} else {
		plans, err = compile.CompileMany(doc.Definition, targets, hit.WorkingDir)
	}
	if err != nil {
		var inc *compile.IncompatibleError
		if errors.As(err, &inc) {
			fmt.Fprintf(os.Stderr, "commandem: %s can't be compiled for %s: %s Compile it for another engine instead, or leave the engine unspecified to skip it.\n", slug, compile.TargetLabel(inc.Target), inc.PlainReason())
			return 1
		}
		fmt.Fprintf(os.Stderr, "commandem: compile %s: %v\n", slug, err)
		return 1
	}
	result := agentCompileResult{Slug: slug, Applied: apply, PropertyDisclosures: describeAgentProperties(doc.Definition)}
	refused := false
	for _, plan := range plans {
		tr := agentCompileTarget{Target: string(plan.Target)}
		for _, w := range plan.Warnings {
			tr.Warnings = append(tr.Warnings, agentCompileWarning{Field: w.Field, Message: w.Message})
		}
		for _, f := range plan.Files {
			full := filepath.Join(hit.WorkingDir, f.Path)
			existing, readErr := os.ReadFile(full)
			found := readErr == nil
			status := compile.ClassifyExisting(existing, found)
			fr := agentCompileFile{Path: f.Path, Status: string(status), MarkerHash: f.MarkerHash}
			if apply {
				switch {
				case !status.Writable(force):
					fr.Refused = true
					refused = true
				case found && bytes.Equal(existing, f.Data):
					// Already current; nothing to write (idempotent re-run).
				default:
					if err := writeAgentDefFile(full, f.Data); err != nil {
						fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", full, err)
						return 1
					}
					fr.Written = true
				}
			}
			tr.Files = append(tr.Files, fr)
		}
		result.Targets = append(result.Targets, tr)
	}
	for _, sk := range skips {
		result.Targets = append(result.Targets, agentCompileTarget{Target: string(sk.Target), Skipped: true, SkipReason: sk.Reason})
	}
	sortCompileTargets(result.Targets)
	exit := 0
	if refused {
		exit = 1
	}
	if asJSON {
		if code := emitJSON(map[string]any{"compile": result}); code != 0 {
			return code
		}
		return exit
	}
	printAgentCompileResult(result)
	if refused {
		fmt.Fprintln(os.Stderr, "commandem: one or more compiled files are hand-authored (unmarked); refused without --force.")
	}
	return exit
}

func printAgentCompileResult(result agentCompileResult) {
	fmt.Printf("Compile plan for %s:\n", result.Slug)
	for _, t := range result.Targets {
		fmt.Printf("  [%s]\n", t.Target)
		if t.Skipped {
			fmt.Printf("    skipped: %s\n", t.SkipReason)
			continue
		}
		if len(t.Files) == 0 {
			fmt.Println("    (no file for this target)")
		}
		for _, f := range t.Files {
			line := fmt.Sprintf("    %s (%s)", f.Path, f.Status)
			if result.Applied {
				switch {
				case f.Refused:
					line += " REFUSED"
				case f.Written:
					line += " written"
				default:
					line += " unchanged"
				}
			}
			fmt.Println(line)
		}
		for _, w := range t.Warnings {
			fmt.Printf("    warning: %s: %s\n", w.Field, w.Message)
		}
	}
	printAgentPropertyDisclosures(os.Stdout, result.PropertyDisclosures)
	if !result.Applied {
		fmt.Println("(dry run; pass --apply to write)")
	}
}

// --- --check --------------------------------------------------------------

type agentDriftEntry struct {
	Slug   string `json:"slug"`
	Target string `json:"target"`
	Path   string `json:"path"`
}

// agentInspectionError is a failed definition inspection, never synthetic
// target drift. Closed stage/reason codes avoid echoing parser input, source
// paths or model identifiers into this new result or its diagnostics.
type agentInspectionError struct {
	Slug   string `json:"slug"`
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
	// Cause (additive, closed vocabulary) says why a compile-stage inspection
	// failed: "definition_invalid" or "render_failed".
	Cause string `json:"cause,omitempty"`
}

// agentCheckSkip is an engine --check left out because the agent is
// incompatible with it. Informational: it never fails the check.
type agentCheckSkip struct {
	Slug   string `json:"slug"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

func cmdAgentsCheck(cmd *cobra.Command, args []string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --check [--json]")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	defStore := agentdef.OpenProject(hit.WorkingDir)
	slugs, err := listProjectAgentSlugs(defStore.Dir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	drift := make([]agentDriftEntry, 0)
	inspectionErrors := make([]agentInspectionError, 0)
	skipped := make([]agentCheckSkip, 0)
	for _, slug := range slugs {
		doc, err := defStore.LoadProject(slug)
		if err != nil {
			inspectionErrors = append(inspectionErrors, agentInspectionError{Slug: slug, Stage: "load", Reason: "definition_load_failed"})
			fmt.Fprintf(os.Stderr, "commandem: agent check could not load definition %q (definition_load_failed).\n", slug)
			continue
		}
		plans, planSkips, err := compile.CompileTolerant(doc.Definition, nil, hit.WorkingDir)
		if err != nil {
			cause := "render_failed"
			if strings.Contains(err.Error(), "invalid definition") {
				cause = "definition_invalid"
			}
			inspectionErrors = append(inspectionErrors, agentInspectionError{Slug: slug, Stage: "compile", Reason: "definition_compile_failed", Cause: cause})
			fmt.Fprintf(os.Stderr, "commandem: agent check default all-target compile attempt failed for %q (definition_compile_failed: %s).\n", slug, cause)
			continue
		}
		for _, sk := range planSkips {
			skipped = append(skipped, agentCheckSkip{Slug: slug, Target: string(sk.Target), Reason: sk.Reason})
		}
		for _, plan := range plans {
			for _, f := range plan.Files {
				full := filepath.Join(hit.WorkingDir, f.Path)
				existing, readErr := os.ReadFile(full)
				if readErr != nil {
					if os.IsNotExist(readErr) {
						continue // StatusNew: nothing on disk to drift from.
					}
					inspectionErrors = append(inspectionErrors, agentInspectionError{Slug: slug, Stage: "artifact", Reason: "target_read_failed"})
					fmt.Fprintf(os.Stderr, "commandem: agent check could not read generated target for %q (target_read_failed).\n", slug)
					continue
				}
				if compile.ClassifyExisting(existing, true) == compile.StatusDrifted {
					drift = append(drift, agentDriftEntry{Slug: slug, Target: string(plan.Target), Path: f.Path})
				}
			}
		}
	}
	ok := len(drift) == 0 && len(inspectionErrors) == 0
	if asJSON {
		if code := emitJSON(map[string]any{"check": map[string]any{"ok": ok, "drift": drift, "inspection_errors": inspectionErrors, "skipped": skipped}}); code != 0 {
			return code
		}
	} else if ok {
		fmt.Println("agents: no drift.")
		for _, sk := range skipped {
			fmt.Printf("note: %s (%s) skipped: %s\n", sk.Slug, sk.Target, sk.Reason)
		}
	} else {
		for _, d := range drift {
			fmt.Printf("drifted: %s (%s) %s (hand-edited since the last compile)\n", d.Slug, d.Target, d.Path)
		}
	}
	if ok {
		return 0
	}
	return 1
}

// --- --import / --export ---------------------------------------------

type agentImportMappingRow struct {
	Field string `json:"field"`
	Class string `json:"class"`
	Note  string `json:"note"`
}

type agentImportResult struct {
	Slug    string                  `json:"slug"`
	Name    string                  `json:"name"`
	Applied bool                    `json:"applied"`
	Mapping []agentImportMappingRow `json:"mapping"`
	// Exists (additive): an agent with this slug is already in the project;
	// --apply refuses without --force.
	Exists bool `json:"exists,omitempty"`
}

// managedModeledTopLevelKeys names the Managed Agents wire object's
// top-level keys internal/agentdef/managed.go models into Definition
// fields (section 1.3's import/export map, top-level only -- the per-field
// nuance there, e.g. toolset permission_policy being lossy-import, is a
// finer grain than a one-row-per-top-level-key preview needs). Anything
// else is retained verbatim in managed.raw (passthrough).
var managedModeledTopLevelKeys = map[string]string{
	"name": "exact", "description": "exact", "system": "exact",
	"model": "exact", "tools": "mapped", "mcp_servers": "exact",
	"skills": "lossy-import", "multiagent": "mapped", "metadata": "exact",
}

func buildManagedImportMapping(data []byte, format agentdef.Format) []agentImportMappingRow {
	obj, err := agentdef.DecodeObject(data, format)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	rows := make([]agentImportMappingRow, 0, len(keys))
	for _, k := range keys {
		class, ok := managedModeledTopLevelKeys[k]
		note := "modeled field"
		if !ok {
			class = "passthrough"
			note = "retained verbatim in managed.raw"
		}
		rows = append(rows, agentImportMappingRow{Field: k, Class: class, Note: note})
	}
	return rows
}

func cmdAgentsImport(cmd *cobra.Command, args []string, source string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	apply, _ := cmd.Flags().GetBool("apply")
	nameOverride, _ := cmd.Flags().GetString("name")
	encodingRaw, _ := cmd.Flags().GetString("encoding")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --import <file|-> [--name N] [--apply] [--json]")
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}

	var data []byte
	var format agentdef.Format
	if source == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: read stdin: %v\n", err)
			return 1
		}
		data = b
		format = sniffManagedFormat(data)
	} else {
		b, err := os.ReadFile(source)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: read %s: %v\n", source, err)
			return 1
		}
		data = b
		if f, err := agentdef.DetectFormat(source); err == nil && f != agentdef.FormatTOML {
			format = f
		} else {
			format = sniffManagedFormat(data)
		}
	}

	def, err := agentdef.ImportManaged(data, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: import: %v\n", err)
		return 1
	}
	if nameOverride != "" {
		def.Name = nameOverride
		def.Slug = agentdef.NormalizeSlug(nameOverride)
		if err := agentdef.Validate(def); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: import --name: %v\n", err)
			return 1
		}
	}

	result := agentImportResult{Slug: def.Slug, Name: def.Name, Mapping: buildManagedImportMapping(data, format)}
	result.Exists, _ = agentNameTaken(hit.WorkingDir, def.Slug)
	force, _ := cmd.Flags().GetBool("force")

	if apply {
		if agentDefSelfGateRefused("--import --apply") {
			return 1
		}
		if result.Exists && !force {
			fmt.Fprintf(os.Stderr, "commandem: an agent named %q already exists in %s; importing would replace it. Use --name to pick another name, or --force to replace it.\n", def.Slug, hit.Name)
			return 1
		}
		encFmt, err := resolveAgentCreateEncoding(encodingRaw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		out, err := agentdef.EncodeWithSchemaRef(def, encFmt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: encode imported agent: %v\n", err)
			return 1
		}
		defStore := agentdef.OpenProject(hit.WorkingDir)
		if err := defStore.SaveProjectFormat(def.Slug, out, encFmt); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: save %s: %v\n", def.Slug, err)
			return 1
		}
		result.Applied = true
	}

	if asJSON {
		return emitJSON(map[string]any{"import": result})
	}
	if result.Applied {
		fmt.Printf("Imported %q as %s (saved).\n", def.Name, def.Slug)
	} else {
		fmt.Printf("Imported %q as %s (dry run; use --apply to save).\n", def.Name, def.Slug)
		if result.Exists {
			fmt.Printf("Note: an agent named %s already exists; --apply will refuse unless you add --force or pick another --name.\n", def.Slug)
		}
	}
	for _, m := range result.Mapping {
		fmt.Printf("  %-14s %-12s %s\n", m.Field, m.Class, m.Note)
	}
	return 0
}

func cmdAgentsExport(cmd *cobra.Command, args []string, name string) int {
	to, _ := cmd.Flags().GetString("to")
	useYAML, _ := cmd.Flags().GetBool("yaml")
	output, _ := cmd.Flags().GetString("output")
	deploy, _ := cmd.Flags().GetBool("deploy")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --export <name> --to managed-agents [--yaml] [--output F] [--deploy [--execute] [--yes]]")
		return 2
	}
	if to != string(agentdef.CompileManaged) {
		fmt.Fprintf(os.Stderr, "commandem: --export requires --to managed-agents (got %q).\n", to)
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if deploy {
		return cmdAgentsDeploy(cmd, doc.Definition)
	}
	format := agentdef.FormatJSON
	if useYAML {
		format = agentdef.FormatYAML
	}
	if doc.Definition.Managed.Raw == "" {
		fmt.Fprintf(os.Stderr, "commandem: %s\n", plainManagedError(doc.Definition, false, errors.New("lacks an explicit modeled configuration")))
		return 1
	}
	data, err := agentdef.ExportManaged(doc.Definition, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %s\n", plainManagedError(doc.Definition, false, err))
		return 1
	}
	printManagedExportWarnings(doc.Definition)
	if output != "" {
		if err := writeAgentDefFile(output, data); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", output, err)
			return 1
		}
		fmt.Printf("Exported %s to %s.\n", slug, output)
		return 0
	}
	os.Stdout.Write(data)
	return 0
}

// cmdAgentsDeploy is `agents <project> --export <name> --to managed-agents
// --deploy`: the create-from-local path (M3b, design-agent-builder.md
// section 5.2's roadmap follow-up, t-8198669e). Unlike plain --export,
// which overlays an edit onto an IMPORTED Managed object, this originates a
// fresh "create agent" request from a locally authored definition
// (agentdef.OriginateManaged) -- the path a template-created or
// hand-authored definition (one that was never `--import`ed) needs to reach
// Managed Agents at all.
//
// Dry-run by default, following the project's "spend LLM tokens / an
// outward write confirms" convention (CLAUDE.md's "--execute = spend"):
// without --execute this only PRINTS the exact request body it would send,
// touching no network. --execute additionally requires the self-gate (an
// unattended run or a plugin may not author/widen/publish its own agent
// definitions, same as --compile --apply/--create --template/--convert/
// --import --apply) and confirms once unless --yes, since creating a
// hosted agent is an outward write even though the create call itself
// spends no tokens (design section 5.2: "Creating an agent spends nothing,
// but it is an outward write, so it confirms once unless --yes").
//
// Scope decision, recorded because the design doc's own CLI shape for this
// ("agents <project> --deploy <slug> --to anthropic", section 5.2) names a
// target fleet surface inline, which this unit's assigned CLI shape
// (--export <name> --to managed-agents --deploy) has no flag slot left
// for: --execute resolves the target by requiring EXACTLY ONE registered
// `--kind managed-agents` fleet surface, refusing as ambiguous when more
// than one is registered. Disambiguating among several is left for a
// future unit (there is exactly one owner-facing need today: `fleet add
// anthropic --kind managed-agents`).
func cmdAgentsDeploy(cmd *cobra.Command, def agentdef.Definition) int {
	execute, _ := cmd.Flags().GetBool("execute")
	yes, _ := cmd.Flags().GetBool("yes")

	object, err := agentdef.OriginateManaged(def)
	if err != nil {
		if def.Managed.Raw != "" {
			fmt.Fprintf(os.Stderr, "commandem: %s was imported from Managed Agents, so it can't be deployed as a new agent. Export it instead (without --deploy) to get its updated definition.\n", def.Slug)
			return 1
		}
		fmt.Fprintf(os.Stderr, "commandem: %s\n", plainManagedError(def, true, err))
		return 1
	}
	preview, err := json.MarshalIndent(object, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: deploy %s: %v\n", def.Slug, err)
		return 1
	}
	printManagedExportWarnings(def)
	if !execute {
		fmt.Printf("Would create a Managed Agents agent from %q (dry run; add --execute to send):\n", def.Slug)
		os.Stdout.Write(preview)
		fmt.Println()
		return 0
	}
	if agentDefSelfGateRefused("--deploy --execute") {
		return 1
	}
	n, code := resolveSingleManagedSurface()
	if n == nil {
		return code
	}
	if !yes {
		fmt.Printf("Create a Managed Agents agent %q on fleet surface %q? This is an outward write. [y/N] ", def.Name, n.Name)
		if !confirmYes() {
			fmt.Println("Aborted.")
			return 1
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	agent, err := deployManagedAgent(ctx, *n, object)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: create managed agent: %v\n", err)
		return 1
	}
	if agent == nil || strings.TrimSpace(agent.ID) == "" {
		fmt.Fprintln(os.Stderr, "commandem: create managed agent response has no agent id; fleet registration is unchanged.")
		return 1
	}
	if err := fleet.LinkManagedAgent(*n, agent.ID); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: created Managed Agents agent %q (id=%s), but could not link it to fleet surface %q: %v\n", def.Name, agent.ID, n.Name, err)
		return 1
	}
	fmt.Printf("commandem: created Managed Agents agent %q (id=%s, version=%d) on %q and linked it as the surface's default agent.\n", def.Name, agent.ID, agent.Version, n.Name)
	return 0
}

// --- --convert --------------------------------------------------------

func cmdAgentsConvert(cmd *cobra.Command, args []string, name string) int {
	asJSON, _ := cmd.Flags().GetBool("json")
	to, _ := cmd.Flags().GetString("to")
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --convert <name> --to toml|yaml|json [--json]")
		return 2
	}
	if to == "" {
		fmt.Fprintln(os.Stderr, "commandem: --convert requires --to toml|yaml|json.")
		return 2
	}
	target, err := agentdef.ParseFormatName(to)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}
	slug := agentdef.NormalizeSlug(name)
	defStore := agentdef.OpenProject(hit.WorkingDir)
	doc, err := defStore.LoadProject(slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	oldPath, oldFormat, err := agentdef.ResolveSource(defStore.Dir(), slug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if oldFormat == target {
		if asJSON {
			return emitJSON(map[string]any{"convert": map[string]any{"slug": slug, "changed": false, "path": oldPath}})
		}
		fmt.Printf("%s is already %s.\n", slug, target)
		return 0
	}
	if agentDefSelfGateRefused("--convert") {
		return 1
	}
	data, err := agentdef.Convert(doc.Definition, target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: convert %s: %v\n", slug, err)
		return 1
	}
	newPath := filepath.Join(defStore.Dir(), slug+agentDefFileExt(target))
	if err := writeAgentDefFile(newPath, data); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", newPath, err)
		return 1
	}
	if err := os.Remove(oldPath); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: wrote %s but could not remove old %s: %v (two definitions now exist for %s; remove one by hand)\n", newPath, oldPath, err, slug)
		return 1
	}
	if asJSON {
		return emitJSON(map[string]any{"convert": map[string]any{"slug": slug, "changed": true, "from": oldPath, "to": newPath}})
	}
	fmt.Printf("Converted %s: %s -> %s.\n", slug, oldPath, newPath)
	return 0
}

// --- --create --template ----------------------------------------------

func cmdAgentsCreateFromTemplate(cmd *cobra.Command, args []string, rawName, templateSlug string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: usage: commandem agents <project> --create <name> --template <slug> [--engine E] [--encoding toml|yaml|json] [--force]")
		return 2
	}
	name := normalizeAgentName(rawName)
	if name == "" {
		fmt.Fprintf(os.Stderr, "commandem: %q is not a usable agent name (need letters/digits).\n", rawName)
		return 2
	}
	if agentDefSelfGateRefused("--create --template") {
		return 1
	}
	hit, code := resolveAgentDefProject(args[0])
	if hit == nil {
		return code
	}

	tpl, err := agentdeftemplates.Store().LoadTemplate(templateSlug)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: template %q: %v\n", templateSlug, err)
		return 1
	}
	def := tpl.Definition
	def.Name = strings.TrimSpace(rawName)
	if def.Name == "" {
		def.Name = name
	}
	def.Slug = name
	def.Provenance.Template = &agentdef.TemplateRef{Name: templateSlug, Version: 1}
	if engineRaw, _ := cmd.Flags().GetString("engine"); engineRaw != "" && engineRaw != "all" {
		eng := agentdef.Engine(engineRaw)
		valid := false
		for _, e := range agentdef.Engines() {
			if e == eng {
				valid = true
				break
			}
		}
		if !valid {
			fmt.Fprintf(os.Stderr, "commandem: unknown --engine %q.\n", engineRaw)
			return 2
		}
		def.Routing.Engine = eng
	}
	if err := agentdef.Validate(def); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if def.Routing.Engine != "" {
		// An engine override the agent can never compile for would write an
		// agent that fails every later --compile; refuse it here instead.
		if _, cerr := compile.Compile(def, agentdef.CompileTarget(def.Routing.Engine), hit.WorkingDir); cerr != nil {
			var inc *compile.IncompatibleError
			if errors.As(cerr, &inc) {
				fmt.Fprintf(os.Stderr, "commandem: can't create %q for %s: %s Create it without --engine, or pick a template that doesn't pin a Claude model.\n", def.Name, compile.TargetLabel(inc.Target), inc.PlainReason())
				return 1
			}
		}
	}

	defStore := agentdef.OpenProject(hit.WorkingDir)
	if taken, kind := agentNameTaken(hit.WorkingDir, def.Slug); taken && kind == "definition" {
		fmt.Fprintf(os.Stderr, "commandem: an agent named %q already exists in %s; use --compile/--convert to change it.\n", def.Slug, hit.Name)
		return 1
	}
	encodingRaw, _ := cmd.Flags().GetString("encoding")
	format, err := resolveAgentCreateEncoding(encodingRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	data, err := agentdef.EncodeWithSchemaRef(def, format)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: encode %s: %v\n", def.Slug, err)
		return 1
	}
	if err := defStore.SaveProjectFormat(def.Slug, data, format); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save %s: %v\n", def.Slug, err)
		return 1
	}

	// "+ claude target, as --create does today" (section 6.1): the legacy
	// --create always wrote a .claude/agents/<name>.md alongside its
	// implicit frontmatter-only shape. The agentdef-backed --create keeps
	// that parity by also compiling + writing the richer claude target.
	force, _ := cmd.Flags().GetBool("force")
	plan, err := compile.Compile(def, agentdef.CompileClaude, hit.WorkingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: compile claude target for %s: %v\n", def.Slug, err)
		return 1
	}
	for _, f := range plan.Files {
		full := filepath.Join(hit.WorkingDir, f.Path)
		existing, readErr := os.ReadFile(full)
		status := compile.ClassifyExisting(existing, readErr == nil)
		if !status.Writable(force) {
			fmt.Fprintf(os.Stderr, "commandem: %s already has a hand-authored %s; the agent definition was saved, but its claude target was not overwritten (use --force).\n", hit.Name, f.Path)
			continue
		}
		if err := writeAgentDefFile(full, f.Data); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: write %s: %v\n", full, err)
			return 1
		}
	}

	disclosures := describeAgentProperties(def)
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		result := map[string]any{
			"slug": def.Slug, "name": def.Name, "template": templateSlug, "project": hit.Name,
		}
		if len(disclosures) != 0 {
			result["property_disclosures"] = disclosures
		}
		return emitJSON(map[string]any{"create": result})
	}
	fmt.Printf("Created agent %q in %s from template %q (invoke it as `%s`).\n", def.Name, hit.Name, templateSlug, def.Slug)
	printAgentPropertyDisclosures(os.Stdout, disclosures)
	return 0
}
