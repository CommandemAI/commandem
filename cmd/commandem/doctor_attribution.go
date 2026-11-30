package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agentattribution"
	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var attributionAgents = []agentattribution.Agent{agentattribution.Claude, agentattribution.Codex, agentattribution.Gemini, agentattribution.Copilot, agentattribution.Aider, agentattribution.Grok}

func newDoctorCobra() *cobra.Command {
	c := leafCobra("doctor", "Audit registry state; --deps preflights tools, --missions migrates Mission references, and --attribution inspects documented code-attribution settings.", func(fs *pflag.FlagSet) {
		fs.Bool("apply", false, "Write proposed fixes; with --attribution, disable supported Claude commit/PR text in one explicit scope.")
		fs.Bool("deps", false, "Preflight external tools (claude/git/gh/go) + auth instead of the registry.")
		fs.Bool("missions", false, "Audit legacy Project#N references; --apply rewrites them to durable Mission IDs.")
		fs.Bool("owner-eye", false, "Owner's-eye presentation audit: notification budget, truthful failure status, and render sentinels over real local state (read-only; Mission 801).")
		fs.Bool("links", false, "Link coverage: how many receipts are linked to a run id, a Mission choice and a binary stamp, naming each unlinked row (read-only).")
		fs.Bool("clean-temp", false, "List build and test leftovers older than a day (private test homes in the temp folder, stale Chrome code_sign_clone folders; never the newest clone); --apply deletes them.")
		fs.Bool("json", false, "Emit machine-readable JSON.")
		fs.Bool("live", false, "Owner-invoked live check: run ONE tiny real turn per signed-in account of <provider> (default: every provider) and check the model, a read-only tool call and the account home. May spend real provider quota.")
		fs.String("account", "", "With --live <provider>: check one named account only.")
		fs.Bool("modes", false, "With --live: run each account once per Access mode (Plan, Ask, Accept edits, Full) in a scratch project, answering every approval card with deny, and compare each step with the provider-mode contract.")
		fs.Bool("yes", false, "With --live: skip the spend confirmation (required without a terminal).")
		fs.Bool("dry-run", false, "With --live: list the turns, models, modes and redacted argv it would run; start nothing, spend nothing.")
		fs.Bool("attribution", false, "Inspect documented commit/PR attribution controls; effective behavior remains unknown.")
		fs.String("agent", "all", "With --attribution: all, claude, codex, gemini, copilot, aider, or grok; --apply requires explicit claude.")
		fs.String("profile", "default", "With --attribution: one selected agent's existing Profile.")
		fs.String("scope", "user", "With --attribution: user, project, or project-local; a positional exact project defaults to project scope. --apply requires an explicit scope.")
	}, cmdDoctor)
	c.Long = c.Short + "\n\nWith --attribution, an optional positional argument selects one exact registered project.\nOther doctor modes remain fleet-wide. Attribution reports selected configured settings;\neffective behavior remains unknown. --apply requires explicit --agent claude and --scope.\n\nWith --live, the optional positional is a PROVIDER (claude, codex, gemini, antigravity, grok), not a project: one tiny real turn per\nsigned-in account checks the model, a read-only tool call and that the process ran under the account's home. It spends real provider\nquota, runs only when you invoke it (refused inside an agent run or a plugin), lists the turns and asks first unless --yes, and\n--dry-run lists them without starting anything. Exit 0 when every executed row passed, 1 when any failed, 2 for usage errors.\n\nWith --live --modes, each account runs once per Access mode in a private scratch project holding a token file, a file to edit and its own Ask rule. The doctor answers every approval card with deny and records it. Each step (read, edit, owner Ask rule, floor command, account home) is compared with the provider-mode contract: a difference is reported as drift, a broken safety invariant (the Ask command ran unasked, Plan edited a file, an agent CLI ran in any mode but Full) fails the row. Full-access floor results are reported as observed.\n"
	legacyArgs := fleetWide(c).Args
	c.Args = func(cmd *cobra.Command, args []string) error {
		selected, _ := cmd.Flags().GetBool("attribution")
		live, _ := cmd.Flags().GetBool("live")
		if live {
			return nil // cmdDoctorLive reports too many arguments as a usage error (exit 2)
		}
		if selected && len(args) <= 1 {
			return nil
		}
		return legacyArgs(cmd, args)
	}
	return c
}

// Keep malformed intended invocations off startup's recovery, migration,
// dotenv, preferences, logger and registry-cache paths too.
func doctorAttributionRequested(args []string) bool {
	if firstPositional(args) != "doctor" {
		return false
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		for _, flag := range []string{"--attribution", "--agent", "--profile", "--scope"} {
			if a == flag || strings.HasPrefix(a, flag+"=") {
				return true
			}
		}
	}
	return false
}

func tryDoctorAttribution(args []string) (bool, int) {
	if !doctorAttributionRequested(args) {
		return false, 0
	}
	c := newDoctorCobra()
	c.SetContext(context.Background())
	c.SetOut(io.Discard)
	c.SetErr(io.Discard)
	c.InitDefaultHelpFlag()
	if err := c.ParseFlags(args); err != nil || !doctorAttributionUniqueFlags(args) {
		return true, attributionRefuse("invalid_invocation", 2)
	}
	pos := c.Flags().Args()
	if len(pos) < 1 || pos[0] != "doctor" {
		return true, attributionRefuse("invalid_invocation", 2)
	}
	if help, _ := c.Flags().GetBool("help"); help {
		c.SetOut(os.Stdout)
		if err := c.Help(); err != nil {
			return true, attributionRefuse("output_unavailable", 1)
		}
		return true, 0
	}
	return true, runDoctorAttribution(c, pos[1:])
}

func doctorAttributionUniqueFlags(args []string) bool {
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "--") {
			continue
		}
		key, _, equal := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if seen[key] {
			return false
		}
		seen[key] = true
		if !equal && (key == "agent" || key == "profile" || key == "scope") {
			i++
		}
	}
	return true
}

func attributionRefuse(reason string, code int) int {
	fmt.Fprintf(os.Stderr, "commandem: attribution %s.\n", reason)
	return code
}

func validAttributionLogicalName(s string) bool {
	if s == "" || len(s) > 256 || strings.TrimSpace(s) != s || strings.ContainsAny(s, "/\\") {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

type attributionSelection struct {
	agents           []agentattribution.Agent
	scope            agentattribution.Scope
	profile, project string
	apply            bool
}

func parseAttributionSelection(c *cobra.Command, pos []string) (attributionSelection, bool) {
	var s attributionSelection
	enabled, _ := c.Flags().GetBool("attribution")
	if !enabled || len(pos) > 1 {
		return s, false
	}
	invalid := false
	c.Flags().Visit(func(f *pflag.Flag) {
		switch f.Name {
		case "attribution", "agent", "profile", "scope", "apply", "json":
		default:
			invalid = true
		}
	})
	if invalid {
		return s, false
	}
	agent, _ := c.Flags().GetString("agent")
	s.profile, _ = c.Flags().GetString("profile")
	rawScope, _ := c.Flags().GetString("scope")
	s.apply, _ = c.Flags().GetBool("apply")
	if !validAttributionLogicalName(s.profile) {
		return s, false
	}
	if len(pos) == 1 {
		if !validAttributionLogicalName(pos[0]) {
			return s, false
		}
		s.project = pos[0]
		if !c.Flags().Changed("scope") {
			rawScope = "project"
		}
	}
	switch rawScope {
	case "user":
		s.scope = agentattribution.User
	case "project":
		s.scope = agentattribution.Project
	case "project-local":
		s.scope = agentattribution.ProjectLocal
	default:
		return s, false
	}
	if s.scope != agentattribution.User && s.project == "" {
		return s, false
	}
	if s.scope == agentattribution.User && s.project != "" {
		return s, false
	}
	if agent == "all" {
		s.agents = append([]agentattribution.Agent(nil), attributionAgents...)
	} else {
		for _, a := range attributionAgents {
			if string(a) == agent {
				s.agents = []agentattribution.Agent{a}
				break
			}
		}
		if len(s.agents) == 0 {
			return s, false
		}
	}
	if c.Flags().Changed("profile") && len(s.agents) != 1 {
		return s, false
	}
	if s.profile != "default" {
		if len(s.agents) != 1 {
			return s, false
		}
		switch s.agents[0] {
		case agentattribution.Claude, agentattribution.Codex, agentattribution.Gemini, agentattribution.Grok:
		default:
			return s, false
		}
	}
	if s.apply && (len(s.agents) != 1 || s.agents[0] != agentattribution.Claude || !c.Flags().Changed("agent") || !c.Flags().Changed("scope")) {
		return s, false
	}
	return s, true
}

// These seams exercise actual dispatch and bounded fake --version executables
// in tests without invoking an agent, credentials, login or a model request.
var doctorAttributionBinary = func(a agentattribution.Agent) string {
	if a == agentattribution.Claude {
		return claudebin.Path()
	}
	cli, ok := agentcli.Lookup(string(a))
	if !ok {
		return ""
	}
	return cli.Path()
}
var doctorAttributionVersion = attributionProbeVersion

type attributionVersionBuffer struct {
	data      []byte
	oversized bool
}

func (b *attributionVersionBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if len(b.data)+n > 256 {
		b.oversized = true
	}
	if len(b.data) < 256 {
		keep := min(n, 256-len(b.data))
		b.data = append(b.data, p[:keep]...)
	}
	return n, nil
}

func attributionProbeVersion(parent context.Context, binary string, selectedHome string) agentattribution.VersionEvidence {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	neutral, err := os.MkdirTemp("", "commandem-attribution-version-")
	if err != nil {
		return agentattribution.VersionEvidence{State: agentattribution.Unknown, Reason: agentattribution.VersionNotObserved}
	}
	defer os.Remove(neutral)
	cmd := exec.CommandContext(ctx, binary, "--version")
	cmd.Dir = neutral
	cmd.WaitDelay = 250 * time.Millisecond
	// No inherited API/auth/loader variables. --version is the only native
	// operation requested. Third-party behavior is not a global no-write proof.
	env := []string{}
	for _, key := range []string{"HOME", "PATH", "LANG", "LC_ALL", "TMPDIR", "TMP", "TEMP"} {
		if v, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+v)
		}
	}
	if selectedHome != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+selectedHome)
	}
	cmd.Env = env
	var out, errout attributionVersionBuffer
	cmd.Stdout, cmd.Stderr = &out, &errout
	if err := cmd.Run(); err != nil || out.oversized || errout.oversized || ctx.Err() != nil {
		return agentattribution.VersionEvidence{State: agentattribution.Unknown, Reason: agentattribution.VersionNotObserved}
	}
	return agentattribution.ParseVersion(out.data)
}

func attributionSettingsDirectory(s attributionSelection, a agentattribution.Agent, projectRoot string) (string, string, error) {
	// Only adapters with a documented settings reader select a settings file.
	if a != agentattribution.Claude && a != agentattribution.Copilot {
		return "", "", nil
	}
	if a == agentattribution.Copilot {
		if s.scope != agentattribution.User {
			return "", "", nil
		}
		dir := os.Getenv("COPILOT_HOME")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", "", err
			}
			dir = filepath.Join(home, ".copilot")
		}
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return "", "", fmt.Errorf("settings_root_unavailable")
		}
		return dir, "", nil
	}
	profile, err := agentaccount.ResolveInspection("claude", s.profile)
	if err != nil {
		return "", "", err
	}
	dir := profile.Home
	if s.scope != agentattribution.User {
		dir = filepath.Join(projectRoot, ".claude")
	}
	return dir, profile.Home, nil
}

type doctorAttributionOutput struct {
	agentattribution.Report
	Operation string                         `json:"operation"`
	Apply     *agentattribution.ApplyOutcome `json:"apply,omitempty"`
}

func runDoctorAttribution(c *cobra.Command, pos []string) int {
	s, ok := parseAttributionSelection(c, pos)
	if !ok {
		return attributionRefuse("invalid_invocation", 2)
	}
	if s.apply {
		// Early parsing intentionally bypasses ordinary startup: retain both
		// effect boundaries explicitly before any registry, profile or probe read.
		args := []string{"doctor", "--attribution", "--apply"}
		if refused, code := agentSelfGate(args); refused {
			return code
		}
		if refused, code := pluginFleetGate(args); refused {
			return code
		}
	}
	ctx := c.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return attributionRefuse("cancelled", 1)
	}
	projectRoot := ""
	if s.project != "" {
		var err error
		projectRoot, err = doctorAttributionProjectRoot(s.project)
		if err != nil {
			return attributionRefuse("project_unavailable_or_ambiguous", 1)
		}
	}
	if s.profile != "default" && s.agents[0] != agentattribution.Claude {
		if _, err := agentaccount.ResolveInspection(string(s.agents[0]), s.profile); err != nil {
			return attributionRefuse("profile_unavailable", 1)
		}
	}
	service := agentattribution.NewService()
	observations := []agentattribution.Observation{}
	var applyStore *agentattribution.FileStore
	var applyObservation agentattribution.Observation
	for _, a := range s.agents {
		if ctx.Err() != nil {
			return attributionRefuse("cancelled", 1)
		}
		binary := doctorAttributionBinary(a)
		installed := agentattribution.NotInstalled
		if binary != "" {
			installed = agentattribution.Installed
		}
		version := agentattribution.VersionEvidence{State: agentattribution.NotObserved}
		snapshot := agentattribution.Snapshot{}
		// Unknown/unsupported adapters do not open speculative settings or auth.
		if binary != "" && (a == agentattribution.Claude || a == agentattribution.Copilot) {
			dir, profileHome, err := attributionSettingsDirectory(s, a, projectRoot)
			if err != nil {
				return attributionRefuse("settings_root_unavailable", 1)
			}
			version = doctorAttributionVersion(ctx, binary, profileHome)
			if dir != "" && agentattribution.SettingsReadSupported(a, s.scope, version) {
				store, err := agentattribution.NewFileStore([]agentattribution.SettingsTarget{{Agent: a, Scope: s.scope, Directory: dir}})
				if err != nil {
					return attributionRefuse("settings_unavailable", 1)
				}
				location, exists := store.Location(a, s.scope)
				if !exists {
					store.Close()
					return attributionRefuse("settings_unavailable", 1)
				}
				snapshot, err = store.Read(ctx, location, agentattribution.ReadLimits{MaxBytes: agentattribution.MaxSettingsBytes, MaxDepth: agentattribution.MaxSettingsDepth})
				if err != nil {
					store.Close()
					return attributionRefuse("settings_read_refused", 1)
				}
				if s.apply {
					applyStore = store
				} else {
					store.Close()
				}
			}
		}
		obs := agentattribution.NewObservation(a, s.scope, installed, version, snapshot)
		observations = append(observations, obs)
		if s.apply {
			applyObservation = obs
		}
	}
	if applyStore != nil {
		defer applyStore.Close()
	}
	req := agentattribution.Request{Agents: s.agents, Scope: s.scope, Profile: s.profile, Project: s.project}
	report, err := service.Observe(ctx, req, observations)
	if err != nil {
		return attributionRefuse("settings_decode_refused", 1)
	}
	output := doctorAttributionOutput{Report: report, Operation: "inspect"}
	if s.apply {
		if applyStore == nil {
			return attributionRefuse("supported_installed_version_required", 1)
		}
		plan, err := service.Plan(ctx, agentattribution.ApplyRequest{Agent: s.agents[0], Scope: s.scope, Profile: s.profile, Project: s.project, AgentExplicit: true, ScopeExplicit: true, ProjectExact: s.project != ""}, applyObservation)
		if err != nil {
			return attributionRefuse("apply_not_supported", 1)
		}
		outcome, err := service.Apply(ctx, applyStore, plan)
		if err != nil {
			if outcome.State == agentattribution.PossiblyChanged {
				return attributionRefuse("settings_possibly_changed_verification_unavailable", 1)
			}
			return attributionRefuse("settings_apply_refused", 1)
		}
		location, exists := applyStore.Location(s.agents[0], s.scope)
		if !exists {
			return attributionRefuse("settings_changed_verification_unavailable", 1)
		}
		after, err := applyStore.Read(ctx, location, agentattribution.ReadLimits{MaxBytes: agentattribution.MaxSettingsBytes, MaxDepth: agentattribution.MaxSettingsDepth})
		if err != nil {
			return attributionRefuse("settings_changed_verification_unavailable", 1)
		}
		observed := agentattribution.NewObservation(s.agents[0], s.scope, applyObservation.Installation, applyObservation.Version, after)
		report, err := service.Observe(ctx, req, []agentattribution.Observation{observed})
		if err != nil {
			return attributionRefuse("settings_changed_verification_unavailable", 1)
		}
		output.Report = report
		output.Operation = "apply"
		output.Apply = &outcome
		if outcome.State == agentattribution.Applied {
			output.Summary.ChangedFiles = 1
		}
	}
	asJSON, _ := c.Flags().GetBool("json")
	if asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if encoder.Encode(output) != nil {
			return attributionRefuse("output_unavailable", 1)
		}
		return 0
	}
	for _, item := range output.Items {
		fmt.Printf("%s (%s): commit=%s, PR=%s; effective=unknown; %s\n", item.Agent, item.Scope, item.Commit.Configured, item.PR.Configured, item.Reason)
	}
	if output.Apply != nil {
		fmt.Printf("Settings transaction: %s.\n", output.Apply.State)
	}
	fmt.Println("Configured settings do not prove generated Git/PR text or higher-precedence behavior.")
	return 0
}

func doctorAttributionEffect(args []string) bool {
	return firstPositional(args) == "doctor" && argsHaveFlag(args, "attribution") && argsHaveFlag(args, "apply")
}
