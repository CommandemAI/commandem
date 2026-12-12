package main

// `commandem doctor` audits the central registry for stale state -- the
// usual culprit is a project the user renamed or moved on disk
// (`MyApp` -> `myname-myapp`, iCloud -> ~/Code, etc.) while
// the registry still points at the old path. It detects two
// failure modes and proposes a fix per registry entry:
//
//   - working_dir missing: search a small set of likely parents for a
//     replacement directory whose name matches or carries one of the
//     configured project-name prefixes (COMMANDEM_PROJECT_PREFIXES) and
//     contains a commandem.toml. Auto-fixable iff there is exactly one
//     unambiguous candidate.
//
//   - working_dir not absolute (e.g. "."): invalid -- git/log/status run in
//     whatever cwd commandem has, so a "." entry can echo unrelated commits into
//     the feed. os.Stat(".") "exists", so the missing check above skips it;
//     this is caught explicitly. Auto-fixable only if the name resolves to one
//     unambiguous candidate; otherwise flagged for a hand-repoint.
//
//   - in-repo commandem.toml's working_dir differs from the registry's:
//     drift that surfaces when the user edits the in-repo manifest
//     but does not re-run `commandem add`. Auto-fixable from the
//     in-repo value (the SPEC source of truth).
//
// Default is read-only ("dry-run is the default" -- same posture as
// `commandem brief` and `commandem sync`). `--apply` writes the
// registry. Nothing in the user's repos is ever modified -- the only
// writes are to ~/Library/Application Support/commandem/projects/*.toml.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/icloud"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/setupstate"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workspace"
)

// dependency-check status values. "ok" = present + usable. "warn" = an
// OPTIONAL tool is installed but half-configured (a real nudge -- carries a
// fix). "skip" = an OPTIONAL tool simply isn't set up (fine, no nag).
// "missing" = a REQUIRED tool is absent (exit 1). So an optional tool you
// never use shows as a quiet "skipped" -- which is exactly the "verify
// optional too, UNLESS skipped" behavior asked for.
const (
	depOK      = "ok"
	depWarn    = "warn"
	depSkip    = "skip"
	depMissing = "missing"
)

// depCheck is one external-dependency preflight result.
type depCheck struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`     // back-compat: true iff Status == "ok"
	Status   string `json:"status"` // ok | warn | skip | missing (additive field)
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix,omitempty"`
}

func dep(name, status string, required bool, detail, fix string) depCheck {
	return depCheck{Name: name, OK: status == depOK, Status: status, Required: required, Detail: detail, Fix: fix}
}

// depsAudit is the full external-dependency preflight: the REQUIRED tools
// (claude/git), plus every OPTIONAL provider + toolchain commandem can lean on
// -- so a new user sees the whole "is my machine set up?" picture at once
// instead of discovering each gap by hitting a wall, one verb at a time.
//
// Optionals that aren't configured show as "skipped" (a quiet dim line, not a
// warning); an optional that's HALF-configured (a provider CLI with no key, a
// local LLM url with no model) shows as a real nudge with the fix. That skip
// state is why there's no `--all` flag: the optionals are always included and
// the ones you don't use stay out of your way on their own.
func depsAudit(asJSON bool) int {
	report, err := collectSetupAgentInventory(context.Background(), "agents")
	return depsAuditWithSetup(asJSON, report, err)
}

// One collected report feeds both the optional account row and OpenAI's
// current/default agent-path projection. Do not re-probe either surface.
func depsAuditWithSetup(asJSON bool, report setupstate.InventoryReport, reportErr error) int {
	var checks []depCheck
	checks = append(checks, setupAgentAccountsDependency(report, reportErr))
	if c, ok := cliCompatDependency(); ok {
		checks = append(checks, c)
	}

	// --- required ---
	if p := claudebin.Path(); p != "" {
		checks = append(checks, dep("claude", depOK, true, p, ""))
	} else {
		checks = append(checks, dep("claude", depMissing, true, "not found on PATH",
			"install Claude Code (https://claude.com/claude-code), then run `claude` once to sign in"))
	}
	// Model-training posture. We can't read the consumer account setting (see
	// claudeTrainingPosture), so consumer auth stays unknown; only the commercial
	// credential family supplies a provider-policy default. Not "required" --
	// this is a disclosure, not a broken dependency.
	{
		st, detail, fix := claudeTrainingPosture()
		checks = append(checks, dep("claude-training", st, false, detail, fix))
	}
	// Pinned claude model IDs vs the CLI's own cache. Local read only; the row
	// is omitted without a cache and never fails the audit.
	if cat, err := claudesrc.Models(); err == nil {
		if c, ok := claudeModelPinsDependency(cat.Entries); ok {
			checks = append(checks, c)
		}
	}
	if p, _ := exec.LookPath("git"); p != "" {
		checks = append(checks, dep("git", depOK, true, p, ""))
	} else {
		checks = append(checks, dep("git", depMissing, true, "not found on PATH", "install git"))
	}

	// --- optional: awareness / build ---
	if _, err := exec.LookPath("gh"); err == nil {
		if exec.Command("gh", "auth", "status").Run() == nil {
			checks = append(checks, dep("gh", depOK, false, "installed + authenticated", ""))
		} else {
			checks = append(checks, dep("gh", depWarn, false, "installed but NOT logged in (PR awareness disabled)", "run `gh auth login`"))
		}
	} else {
		checks = append(checks, dep("gh", depSkip, false, "not set up (optional; enables PR/review awareness)", "brew install gh && gh auth login"))
	}
	if p, _ := exec.LookPath("go"); p != "" {
		checks = append(checks, dep("go", depOK, false, p, ""))
	} else {
		checks = append(checks, dep("go", depSkip, false, "not set up (optional; only needed to build from source)", "install Go from https://go.dev/dl"))
	}

	// --- optional: LLM providers (eval/route/analysis; interactive chat is claude-bound) ---
	checks = append(checks, geminiDepCheck(), openaiDepCheckWithSetup(report, reportErr), localLLMDepCheck(), appleDepCheck())

	// --- optional: app toolchain ---
	checks = append(checks,
		toolDep("node", "JS-project blueprints (site/blog/docs/dashboard/store)", "install Node (https://nodejs.org) or `brew install node`"),
		toolDep("swift", "building the macOS menubar app", "install Xcode / the Swift toolchain"),
		toolDep("xcodegen", "generating the iOS Xcode project", "brew install xcodegen"),
	)

	if asJSON {
		return emitJSON(map[string]any{"deps": checks})
	}

	fmt.Println("commandem: dependency preflight (required + optional):")
	var missingRequired bool
	var nOK, nWarn, nSkip int
	for _, c := range checks {
		var mark string
		switch c.Status {
		case depOK:
			mark, nOK = "ok", nOK+1
		case depWarn:
			mark, nWarn = " !", nWarn+1
		case depSkip:
			mark, nSkip = " -", nSkip+1
		default: // missing (required)
			mark, missingRequired = "XX", true
		}
		fmt.Printf("  [%-2s] %-9s %s\n", mark, c.Name, c.Detail)
		if c.Fix != "" && c.Status != depOK {
			fmt.Printf("            -> %s\n", c.Fix)
		}
	}
	fmt.Printf("  %d ok, %d need attention, %d optional not set up.\n", nOK, nWarn, nSkip)
	if missingRequired {
		return 1
	}
	return 0
}

// Gemini owns authentication validation, including cached Google login.
//
// Aligned with `clis`'s gemini canary (unit Q4, the accounts wizard design note (internal);
// cliCanary in cmd/commandem/clis.go) rather than drifting its own verdict:
// an observed IneligibleTierError (a non-transient account-tier rejection,
// seen live 2026-10-13 -- retrying it does nothing) or a 429 quota
// observation both outrank a bare "CLI is installed" read, and a CLI with
// NO key is a real nudge (warn), never a clean ok -- a cached login alone
// does not prove a headless/unattended call will actually succeed, which is
// exactly the gap `clis`'s "no API key in env (headless calls will fail)"
// note already named.
func geminiDepCheck() depCheck {
	hasKey := os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_AI_STUDIO_API_KEY") != "" ||
		os.Getenv("GEMINI_ENTERPRISE_AGENT_PLATFORM_API_KEY") != ""
	cliAvailable := geminibin.Path() != ""
	if ineligible, at := agents.GeminiIneligibleObservation(); ineligible {
		return dep("gemini", depWarn, false,
			"observed IneligibleTierError at "+at.UTC().Format(time.RFC3339)+" (consumer Google OAuth rejected for this CLI's free tier)",
			"migrate to Antigravity, or set GEMINI_API_KEY (Commandem selects it for its own turns without changing your Gemini settings)")
	}
	if exhausted, at := agents.GeminiQuotaObservation(); exhausted {
		return dep("gemini", depWarn, false,
			"observed 429 exhaustion at "+at.UTC().Format(time.RFC3339)+" (may be transient; retry to refresh)", "")
	}
	switch {
	case hasKey:
		return dep("gemini", depOK, false, "Gemini API key set (CLI + HTTP paths usable)", "")
	case cliAvailable:
		return dep("gemini", depWarn, false,
			"Gemini CLI installed without an API key (Gemini needs an API key; personal Google accounts use Antigravity)",
			"use Antigravity, or set GEMINI_API_KEY or GOOGLE_AI_STUDIO_API_KEY")
	default:
		return dep("gemini", depSkip, false, "Gemini not set up (needs an API key; personal Google accounts use Antigravity)",
			"use Antigravity, or set GEMINI_API_KEY or GOOGLE_AI_STUDIO_API_KEY")
	}
}

// codexLoggedIn confirms only the current/default Codex profile through the
// shared typed setup evidence. Another named profile cannot certify this path.
func codexLoggedIn() bool {
	report, err := collectSetupAgentInventory(context.Background(), "codex")
	return setupDefaultCodexReady(report, err)
}

func openaiDepCheck() depCheck {
	hasKey := os.Getenv("OPENAI_API_KEY") != ""
	cli := codexbin.Path() != ""
	if hasKey || !cli {
		return openaiDepDecision(hasKey, cli, false)
	}
	report, err := collectSetupAgentInventory(context.Background(), "codex")
	return openaiDepCheckWithSetup(report, err)
}

// openaiDepDecision is the pure decision behind openaiDepCheck, split out so
// the four states can be unit-tested without a codex install or a real login.
func openaiDepDecision(hasKey, cli, loggedIn bool) depCheck {
	switch {
	case hasKey:
		return dep("openai", depOK, false, "OPENAI_API_KEY set", "")
	// A SUBSCRIPTION LOGIN IS NOT A HALF-CONFIGURED KEY. This branch used to
	// warn "codex CLI installed but no OPENAI_API_KEY -> set OPENAI_API_KEY",
	// which mislabelled a fully working agent as needing attention: codex
	// authenticates via `codex login` (ChatGPT), and on that auth alone it
	// drives `chat --agent codex` and the the study harnesses perfectly well
	// (R13b ran 60 codex trials, zero empty, with no key set). The nudge was
	// telling the owner to fix something that was not broken -- and a preflight
	// that cries wolf is one you stop reading.
	//
	// The distinction the check was missing is that ONE name covers TWO paths:
	// the codex CLI AGENT path (subscription auth) and the openai HTTP provider
	// used by eval/route (key only). Report which of the two is live instead of
	// collapsing them.
	case cli && loggedIn:
		return dep("openai", depOK, false,
			"codex CLI logged in (agent path usable); no OPENAI_API_KEY, so the HTTP provider for eval/route is not",
			"set OPENAI_API_KEY only if you want openai as an eval/route provider")
	case cli:
		return dep("openai", depWarn, false,
			"codex CLI installed but NOT logged in and no OPENAI_API_KEY",
			"run `codex login` for the agent path, or set OPENAI_API_KEY for eval/route")
	default:
		return dep("openai", depSkip, false, "not set up (optional LLM provider for eval/route)", "set OPENAI_API_KEY")
	}
}

func localLLMDepCheck() depCheck {
	url := os.Getenv("COMMANDEM_LOCAL_LLM_URL")
	model := os.Getenv("COMMANDEM_LOCAL_LLM_MODEL")
	switch {
	case url != "" && model != "":
		// Surface the CONSEQUENCE, not just the config: the router breaks the
		// free-vs-free tie with apple by capability (localLeanCovers/promoteLocal),
		// so tell the user which on-device model actually wins.
		tier := llm.EffectiveLocalTier()
		verdict := "auto-preferred over the on-device (apple) model for cheap tasks"
		if tier == "low" {
			verdict = "weaker than the on-device (apple) model, which will win cheap tasks; " +
				"pull a bigger model (e.g. a :14b/:32b) to have this preferred"
		}
		return dep("local", depOK, false,
			fmt.Sprintf("configured (%s, %s) [tier: %s -- %s]", url, model, tier, verdict), "")
	case url != "" || model != "":
		return dep("local", depWarn, false, "half-configured (needs BOTH url + model)",
			"set COMMANDEM_LOCAL_LLM_URL and COMMANDEM_LOCAL_LLM_MODEL")
	default:
		// Discoverability: on a Mac the on-device `apple` model is free + zero-config
		// but FIXED-SMALL (~4K window). Most users never learn they can point
		// commandem at ollama and get a much stronger FREE model that the router will
		// automatically prefer. Say so here -- it's the only place they'd find out.
		return dep("local", depSkip, false,
			"not set up (optional). The on-device `apple` model is free but fixed-small "+
				"(~4K window); a local server lets you run a BIGGER free model, and commandem "+
				"auto-prefers it when it's stronger",
			"install ollama, `ollama pull qwen2.5-coder:14b`, then set "+
				"COMMANDEM_LOCAL_LLM_URL=http://localhost:11434/v1 + COMMANDEM_LOCAL_LLM_MODEL")
	}
}

// appleDepCheck looks for the on-device helper installed next to the binary
// (build.sh install drops polaris-generate at ~/go/bin). Its presence is the
// checkable signal; whether Apple Intelligence is actually ready at call time
// is a runtime probe the eval layer does.
func appleDepCheck() depCheck {
	// Ask the PROVIDER where its helper is, rather than re-deriving it here --
	// the duplicate lookup drifted at the rename and reported the opposite of
	// what the router did.
	if helper := llm.AppleHelperPath(); helper != "" {
		return dep("apple", depOK, false, "on-device helper installed ("+filepath.Base(helper)+")", "")
	}
	return dep("apple", depSkip, false, "on-device Apple model not set up (macOS 26 + Apple Intelligence)",
		"build it: ./menubar/build.sh install (drops commandem-generate beside the commandem binary)")
}

// toolDep is the simple present-or-skipped optional toolchain check.
func toolDep(name, purpose, fix string) depCheck {
	if p, err := exec.LookPath(name); err == nil {
		return dep(name, depOK, false, p, "")
	}
	return dep(name, depSkip, false, "not set up (optional; "+purpose+")", fix)
}

// likelyParents are the directories `commandem doctor` searches for a
// missing project. Ordered by likelihood for the conventional commandem
// user; expanding this list is harmless beyond a small CPU cost.
// COMMANDEM_DOCTOR_PARENTS (a `:`-separated list of absolute dirs) PREPENDS
// to the defaults, so the recovery search isn't hardcoded to one machine's
// layout (Gemini-audit portability note).
func likelyParents() []string {
	home, _ := os.UserHomeDir()
	defaults := []string{
		filepath.Join(home, "Code"),
		filepath.Join(home, "Documents", "Shared"),
		filepath.Join(home, "Library", "Mobile Documents",
			"com~apple~CloudDocs", "Code"),
	}
	if env := os.Getenv("COMMANDEM_DOCTOR_PARENTS"); env != "" {
		var extra []string
		for _, p := range strings.Split(env, ":") {
			if p = strings.TrimSpace(p); p != "" {
				extra = append(extra, p)
			}
		}
		return append(extra, defaults...)
	}
	return defaults
}

// renamePrefixes are the conventional prefixes a moved project may have
// picked up; "" matches the bare basename. The default is just "" (no
// personal naming baked in); set COMMANDEM_PROJECT_PREFIXES (comma-separated,
// e.g. "myname-,work-") to also match your own project-name convention.
func renamePrefixesList() []string {
	if env := os.Getenv("COMMANDEM_PROJECT_PREFIXES"); env != "" {
		out := []string{""}
		for _, p := range strings.Split(env, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return []string{""}
}

type doctorIssue struct {
	Name       string `json:"name"`
	ConfigPath string `json:"config_path"`                   // the on-disk registry toml; the file we'd write to
	Current    string `json:"current"`                       // registry's working_dir
	Suggested  string `json:"suggested"`                     // proposed new working_dir; "" if no candidate found
	Kind       string `json:"kind"`                          // "missing", "drift", "no-manifest"
	InRepoWD   string `json:"in_repo_working_dir,omitempty"` // in-repo commandem.toml's working_dir (for drift)
}

func cmdDoctor(cmd *cobra.Command, args []string) int {
	if selected, _ := cmd.Flags().GetBool("attribution"); selected {
		return runDoctorAttribution(cmd, args)
	}
	for _, name := range []string{"agent", "profile", "scope", "attribution"} {
		if cmd.Flags().Changed(name) {
			return attributionRefuse("invalid_invocation", 2)
		}
	}
	if live, _ := cmd.Flags().GetBool("live"); live {
		return cmdDoctorLive(cmd, args)
	}
	for _, name := range []string{"account", "yes", "dry-run", "modes"} {
		if cmd.Flags().Changed(name) {
			fmt.Fprintf(os.Stderr, "commandem: doctor --%s needs --live.\n", name)
			return 2
		}
	}
	apply, _ := cmd.Flags().GetBool("apply")
	asJSON, _ := cmd.Flags().GetBool("json")
	deps, _ := cmd.Flags().GetBool("deps")
	missions, _ := cmd.Flags().GetBool("missions")
	ownerEye, _ := cmd.Flags().GetBool("owner-eye")
	linksMode, _ := cmd.Flags().GetBool("links")
	cleanTemp, _ := cmd.Flags().GetBool("clean-temp")
	exclusive := 0
	for _, b := range []bool{deps, missions, ownerEye, linksMode, cleanTemp} {
		if b {
			exclusive++
		}
	}
	if exclusive > 1 {
		fmt.Fprintln(os.Stderr, "commandem: doctor --deps, --missions, --owner-eye, --links, and --clean-temp are mutually exclusive.")
		return 2
	}

	if cleanTemp {
		return cmdDoctorCleanTemp(apply, asJSON)
	}

	// --deps is a separate preflight: external tools + auth, not the registry.
	if deps {
		return depsAudit(asJSON)
	}
	if missions {
		return cmdDoctorMissions(apply, asJSON)
	}
	// --owner-eye is Mission 801's presentation audit: notification
	// budget, truthful failure status, and render sentinels over real
	// local state. Read-only like every other doctor mode; never applies.
	if ownerEye {
		return cmdDoctorOwnerEye(asJSON)
	}
	// --links is the stage-1 link coverage instrument (read-only).
	if linksMode {
		return cmdDoctorLinks(asJSON)
	}

	projects, invalid, err := registry.LoadFromCollect(registry.Dir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: load registry: %v\n", err)
		return 1
	}

	// Undecodable / invalid registry tomls are skipped by every other
	// surface (so one bad file can't blank them); doctor is where they
	// get reported. These are user-meaningful registration records, so
	// they are flagged for a hand-fix, never auto-quarantined.
	hadInvalid := len(invalid) > 0
	if hadInvalid {
		fmt.Printf("commandem: %d unreadable registry file(s) -- skipped everywhere, fix by hand:\n", len(invalid))
		for _, iv := range invalid {
			fmt.Printf("  [x]  %s\n       %s\n", iv.Path, iv.Err)
		}
		fmt.Println()
	}

	var (
		okCount     int
		issues      []doctorIssue
		unfixable   []doctorIssue
		applied     int
		applyFailed int
	)

	// Registered workbenches whose folder is gone are reported (and, with
	// --apply, removed) as dead workbench entries, not as ordinary missing
	// working_dir issues.
	deadWB := scanDeadWorkbenches(projects, "")
	deadNames := map[string]bool{}
	for _, e := range deadWB.Entries {
		deadNames[e.Project] = true
	}
	deadWBFailed := 0
	if apply && !asJSON { // --json stays report-only
		deadWBFailed = applyDeadWorkbenches(&deadWB)
	}

	for _, p := range projects {
		if deadNames[p.Name] {
			continue
		}
		issue := classify(p)
		if issue == nil {
			okCount++
			continue
		}
		if issue.Suggested == "" {
			unfixable = append(unfixable, *issue)
		} else {
			issues = append(issues, *issue)
		}
	}

	// Idle agent workbenches: one bounded stat/du pass across every
	// registered project's workbenches (the same scan `workbench prune`
	// does, shared via computeFleetWorkbenchUsage), reported as a health
	// signal rather than a failure -- the trigger (2026-10-13, 203
	// workbenches / 453 GB) was discovered by hand; doctor now says so, and
	// also refreshes the cache `commandem status`'s banner reads, so the
	// cheapest way to keep that banner current is simply running doctor.
	idleWB, idleWBErr := computeFleetWorkbenchUsage()
	if idleWBErr == nil {
		_ = writeWorkbenchUsageCache(idleWB) // best-effort; a write failure never blocks doctor
	}

	// Stale fleet nodes: a registered Outpost node unreachable on repeated
	// pulls (e.g. the owner's own (owner request), 2026-10-14) used to
	// print the same stderr warning on every single `queue`/status pull
	// forever; that's now demoted to once per hour (noteUnreachableNodes,
	// cmd/commandem/fleet.go), which means the problem can go quiet without
	// going AWAY. This reads the persisted health record every one of those
	// pulls already wrote (fleet.RecordReachability) -- no network, no new
	// pull -- so a persistently-dead node is still a named, visible finding
	// with its fix, even while the stderr note itself stays silent.
	var staleFleetNodes []string
	if fleetNodes, ferr := fleet.List(); ferr == nil {
		staleFleetNodes = fleet.StaleNodes(fleetNodes)
	}

	// Push-audit: origin/main advancing with no local push on record
	// (internal/pushaudit; the 2026-10-15/10-20 "who pushed this" shape).
	// Never touches the network -- both inputs are already-local history.
	pushAuditResults := sweepPushAudit(projects)

	// Link coverage: a non-failing signal (never changes the exit code).
	linkRep, linkErr := computeLinkCoverage()
	archFail := archivedFailureCoverage()

	// Workspace members naming no registered project: the shape a rename left
	// behind before rename carried workspaces (the project vanishes from the
	// active workspace). Report-only; the fix is `workspace add/drop`.
	wsProjects := make([]project.Project, 0, len(projects))
	for _, p := range projects {
		wsProjects = append(wsProjects, project.Project{Name: p.Name, WorkingDir: p.WorkingDir})
	}
	staleMembers := workspace.StaleMembers(wsProjects)
	if staleMembers == nil {
		staleMembers = []workspace.StaleMember{}
	}

	manifestProblems := sweepManifestProblems(projects)

	if asJSON {
		// Report-only (never applies): structured findings for scripts/MCP.
		jsonBuildFails := sweepHookBuildFailures(projects)
		if jsonBuildFails == nil {
			jsonBuildFails = []hookBuildFailure{}
		}
		if staleFleetNodes == nil {
			staleFleetNodes = []string{}
		}
		if pushAuditResults == nil {
			pushAuditResults = []pushAuditFinding{}
		}
		out, _ := json.MarshalIndent(map[string]any{
			"checked":             len(projects),
			"ok":                  okCount,
			"issues":              issues,
			"unfixable":           unfixable,
			"invalid":             invalid,
			"hook_build_failures": jsonBuildFails,
			"idle_workbenches": map[string]any{
				"count":   idleWB.IdleCount,
				"bytes":   idleWB.IdleBytes,
				"checked": idleWB.Checked,
			},
			"stale_fleet_nodes":       staleFleetNodes,
			"push_audit":              pushAuditResults,
			"dead_workbenches":        deadWB,
			"links":                   linkJSON(linkRep, linkErr),
			"archived_failures":       archFail,
			"stale_workspace_members": staleMembers,
			"manifest_problems":       manifestProblems,
		}, "", "  ")
		fmt.Println(string(out))
		if len(issues) > 0 || len(unfixable) > 0 || hadInvalid || len(jsonBuildFails) > 0 || len(manifestProblems) > 0 {
			return 1
		}
		return 0
	}

	// Print summary first so the user sees the lay of the land before
	// the per-project rows scroll past.
	total := len(projects)
	fmt.Printf("commandem: %d project(s) checked  --  %d ok, %d fixable, %d unfixable\n\n",
		total, okCount, len(issues), len(unfixable))

	for _, m := range staleMembers {
		fmt.Printf("[!]  workspace %q lists %q, which is not a registered project\n", m.Workspace, m.Member)
		if m.Candidate != "" {
			fmt.Printf("   likely renamed to %q (same folder name). Fix: commandem workspace add %s %q && commandem workspace drop %s %q\n",
				m.Candidate, m.Workspace, m.Candidate, m.Workspace, m.Member)
		} else {
			fmt.Printf("   Fix: commandem workspace drop %s %q (or re-register the project)\n", m.Workspace, m.Member)
		}
	}
	for _, i := range issues {
		fmt.Printf("[!]  %-26s  [%s]\n", i.Name, i.Kind)
		fmt.Printf("   current:    %s\n", i.Current)
		fmt.Printf("   suggested:  %s\n", i.Suggested)
		if i.Kind == "drift" {
			fmt.Printf("   reason:     in-repo commandem.toml carries the new working_dir\n")
		}
		if !apply {
			continue
		}
		if err := patchWorkingDir(i.ConfigPath, i.Suggested); err != nil {
			fmt.Fprintf(os.Stderr, "   apply FAILED: %v\n", err)
			applyFailed++
			continue
		}
		fmt.Println("   applied.")
		applied++
	}

	if len(unfixable) > 0 {
		fmt.Println()
		fmt.Println("Could not auto-fix:")
		for _, i := range unfixable {
			switch i.Kind {
			case "stale-manifest":
				fmt.Printf("!  %-26s  in-repo commandem.toml is stale\n", i.Name)
				fmt.Printf("   registry says:     %s   (correct, exists)\n", i.Current)
				fmt.Printf("   in-repo manifest:  %s   (does not exist)\n", i.InRepoWD)
				fmt.Printf("   fix:               edit %s/commandem.toml and update working_dir to match the registry.\n", i.Current)
			case "stale-glob":
				fmt.Printf("!  %-26s  log_glob matches zero files\n", i.Name)
				fmt.Printf("   log_glob:    %q\n", i.InRepoWD)
				fmt.Printf("   working_dir: %s\n", i.Current)
				fmt.Printf("   effect:      `commandem log %q` and the Log tab can't auto-locate a log.\n", i.Name)
				fmt.Printf("   fix:         edit %s/commandem.toml to a glob that matches your actual log filenames, then `commandem add %s`.\n", i.Current, i.Current)
			case "relative":
				fmt.Printf("!  %-26s  working_dir is not an absolute path\n", i.Name)
				fmt.Printf("   working_dir: %q  (relative -- git/log/status would run in the wrong place)\n", i.Current)
				fmt.Printf("   fix:         set an absolute path, e.g. edit %s, or re-register with `commandem add /absolute/path`.\n", i.ConfigPath)
			case "no-remote":
				fmt.Printf("!  %-26s  git repo has NO remote (this work exists only on this machine)\n", i.Name)
				fmt.Printf("   fix:  git -C %q remote add origin <url>  (then push)\n", i.Current)
				fmt.Printf("   or:   set forge = \"none\" in its commandem.toml if local-only is deliberate.\n")
			case "no-manifest":
				fmt.Printf("?  %-26s  current: %s\n", i.Name, i.Current)
				fmt.Printf("   (path exists but has no commandem.toml; `commandem init` to scaffold one)\n")
			default:
				fmt.Printf("?  %-26s  current: %s  (no unambiguous candidate found)\n",
					i.Name, i.Current)
			}
		}
	}

	// iCloud conflicted-copy sweep: the standing iCloud-hygiene directive
	// calls for removing "<base> <N>.<ext>" duplicates iCloud leaves behind.
	// Dry-run lists them; --apply removes (the real file is in git).
	conflicts := sweepConflicts(projects, apply)

	// core.hooksPath left behind by a folder rename silently disables EVERY
	// git hook in a repo (secret scan included). See brokenHooksPath.
	brokenHooks := sweepHooksPath(projects, apply)

	// A background app build the post-commit hook recorded as FAILED: the
	// installed Commandem.app is behind the commit. Not auto-fixable here
	// (the fix is whatever broke the build); the hook retries that sha on
	// the next commit.
	buildFails := sweepHookBuildFailures(projects)
	if len(buildFails) > 0 {
		fmt.Println()
		fmt.Println("Background app build FAILED (the installed app is behind the commit):")
		for _, f := range buildFails {
			sha := f.SHA
			if len(sha) > 8 {
				sha = sha[:8]
			}
			fmt.Printf("!  %-26s  %s at %s: %s\n", f.Project, sha, f.At, f.Reason)
			fmt.Printf("   log:  %s\n", f.Log)
			fmt.Printf("   fix:  fix the cause, then commit again (the hook retries that sha), or run './menubar/build.sh release install' by hand.\n")
		}
	}

	if idleWB.IdleCount > 0 {
		fmt.Println()
		fmt.Printf("Idle agent workbenches: %d idle, %s -- not failing, but worth clearing:\n",
			idleWB.IdleCount, humanBytes(idleWB.IdleBytes))
		fmt.Println("   fix:  commandem workbench prune --apply")
	}

	printDeadWorkbenches(deadWB, apply)

	if len(staleFleetNodes) > 0 {
		fmt.Println()
		fmt.Printf("Stale fleet node(s): %d unreachable on %d+ consecutive pulls -- not failing, but worth removing:\n",
			len(staleFleetNodes), fleet.StaleFailureFloor)
		for _, name := range staleFleetNodes {
			fmt.Printf("!  %-26s  fix:  commandem fleet rm %s\n", name, name)
		}
	}

	printPushAuditFindings(pushAuditResults)
	printManifestProblems(manifestProblems)

	fmt.Println()
	fmt.Println(archivedFailureCoverageText(archFail))

	if linkErr == nil {
		fmt.Println()
		fmt.Print(linkRep.Text())
		fmt.Println("   detail:  commandem doctor --links")
	}

	if !apply && (len(issues) > 0 || len(conflicts) > 0 || len(brokenHooks) > 0) {
		fmt.Println()
		fmt.Println("Re-run with --apply to write the suggested fixes.")
	}
	if applyFailed > 0 || deadWBFailed > 0 {
		return 1
	}
	if len(manifestProblems) > 0 {
		return 1 // apply cannot repair a merge conflict; the finding stands until fixed
	}
	if hadInvalid {
		// Unreadable registry files are a real problem doctor exists to
		// surface; signal it in the exit code (they need a hand-fix).
		return 1
	}
	// A broken hooksPath means the repo's guardrails are silently OFF, so it
	// exits non-zero like any other unrepaired finding -- a scripted caller
	// should be able to notice it.
	if !apply && (len(issues) > 0 || len(brokenHooks) > 0 || len(buildFails) > 0) {
		return 1
	}
	if applied > 0 {
		fmt.Printf("\napplied %d fix(es). Re-run `commandem doctor` to confirm.\n", applied)
	}
	return 0
}

// sweepConflicts scans every registered project's working dir for iCloud
// conflicted-copy files and lists them; with apply=true it removes them
// (the real, un-numbered file stays). Returns the conflicts found (for the
// caller's exit/summary logic). Safe by construction: icloud.FindConflicts
// only reports a duplicate whose real counterpart exists alongside it.
func sweepConflicts(projects []registry.ProjectConfig, apply bool) []icloud.Conflict {
	var all []icloud.Conflict
	for _, p := range projects {
		if p.WorkingDir == "" {
			continue
		}
		found, err := icloud.FindConflicts(p.WorkingDir)
		if err != nil || len(found) == 0 {
			continue
		}
		all = append(all, found...)
	}
	if len(all) == 0 {
		return nil
	}
	fmt.Println()
	fmt.Printf("iCloud conflicted copies (%d):\n", len(all))
	for _, c := range all {
		fmt.Printf("~  %s\n", c.Path)
		if apply {
			if err := icloud.Remove(c); err != nil {
				fmt.Fprintf(os.Stderr, "   remove FAILED: %v\n", err)
			} else {
				fmt.Println("   removed.")
			}
		}
	}
	return all
}

// hooksPathFinding is one repo whose core.hooksPath names a missing directory.
type hooksPathFinding struct {
	Name string
	Dir  string
	Path string
}

// brokenHooksPath reports whether core.hooksPath is set but names a directory
// that does not exist -- the case where git silently runs NO hooks AT ALL.
//
// WHY THIS CHECK EXISTS (2026-09-06). Three repos in this fleet -- Commandem,
// Exampleapp and Samplebot -- each carried a core.hooksPath left behind by a FOLDER
// RENAME, still pointing at its pre-rename path. Git does not warn when the
// hooks directory is missing; it simply runs nothing. So each repo had no
// pre-commit gofmt/vet, NO SECRET-SCAN GATE, no pre-push test gate and no
// post-commit install -- while correct, executable hooks sat unused in
// .git/hooks. Every guardrail was off and nothing said so. That invisibility is
// exactly what doctor exists to surface, and the rename directive already
// covers migrating chat history on a rename; this is the same class.
//
// There is a second-order trap worth knowing: `make hooks` resolves its target
// with `git rev-parse --git-path hooks`, which RESPECTS core.hooksPath -- so
// the documented repair would install into the missing directory and report
// success. The config has to be unset first, which is what --apply does.
//
// A path that EXISTS is never reported, even when it points outside the repo:
// .husky/_ and shared hook directories are legitimate setups. Same
// only-when-provably-wrong discipline as sweepConflicts.
func brokenHooksPath(repoDir, hooksPath string) bool {
	hooksPath = strings.TrimSpace(hooksPath)
	if hooksPath == "" {
		return false
	}
	p := hooksPath
	if !filepath.IsAbs(p) {
		p = filepath.Join(repoDir, p)
	}
	st, err := os.Stat(p)
	return err != nil || !st.IsDir()
}

// sweepHooksPath lists repos whose core.hooksPath points nowhere; with
// apply=true it unsets the key so the repo's own .git/hooks is authoritative
// again. Unsetting is the right fix rather than rewriting the path: the value
// is a leftover, and .git/hooks already holds the intended hooks.
func sweepHooksPath(projects []registry.ProjectConfig, apply bool) []hooksPathFinding {
	var all []hooksPathFinding
	for _, p := range projects {
		wd := p.WorkingDir
		if wd == "" {
			continue
		}
		// .git is a dir in a normal clone and a FILE in a worktree; Stat
		// accepts both, and a non-repo simply has neither.
		if _, err := os.Stat(filepath.Join(wd, ".git")); err != nil {
			continue
		}
		hp := gitOut(wd, "config", "--get", "core.hooksPath")
		if !brokenHooksPath(wd, hp) {
			continue
		}
		all = append(all, hooksPathFinding{Name: p.Name, Dir: wd, Path: hp})
	}
	if len(all) == 0 {
		return nil
	}
	fmt.Println()
	fmt.Printf("core.hooksPath points at a missing directory (%d) -- git runs NO hooks in these repos:\n", len(all))
	for _, f := range all {
		fmt.Printf("!  %s\n   %s\n   points at: %s (missing)\n", f.Name, f.Dir, f.Path)
		if !apply {
			continue
		}
		if err := exec.Command("git", "-C", f.Dir, "config", "--unset", "core.hooksPath").Run(); err != nil {
			fmt.Fprintf(os.Stderr, "   unset FAILED: %v\n", err)
			continue
		}
		fmt.Println("   unset -- .git/hooks is authoritative again.")
	}
	return all
}

// classify inspects one project and returns a doctorIssue if it has
// a fixable or unfixable problem, or nil if it's healthy.
func classify(p registry.ProjectConfig) *doctorIssue {
	wd := p.WorkingDir
	issue := func(kind, suggested string) *doctorIssue {
		return &doctorIssue{Name: p.Name, ConfigPath: p.ConfigPath,
			Current: wd, Kind: kind, Suggested: suggested}
	}
	if wd == "" {
		return issue("missing", "")
	}
	if !filepath.IsAbs(wd) {
		// A relative working_dir (e.g. ".") is invalid: git/log/status would run
		// in whatever cwd commandem happens to have (the activity feed showed a "."
		// entry echoing commandem's OWN commits). os.Stat(".") "exists", so the
		// missing-dir check below never catches it -- this is its own case.
		// Auto-fix only if the project name resolves to one unambiguous candidate.
		return issue("relative", findCandidate(p.Name))
	}

	st, err := os.Stat(wd)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !st.IsDir()) {
		// The conventional case: working_dir is gone. Hunt for a
		// renamed/moved candidate.
		return issue("missing", findCandidate(p.Name))
	}
	if err != nil {
		return issue("missing", "")
	}

	// Path exists. Check for drift between the in-repo commandem.toml
	// and the registry. Two flavors:
	//   - in-repo points elsewhere AND that elsewhere exists:
	//     the SPEC source of truth has moved; propose pulling the
	//     registry into line ("drift", auto-fixable).
	//   - in-repo points elsewhere but that elsewhere is gone:
	//     the in-repo manifest is itself stale ("stale-manifest").
	//     NOT auto-fixable -- the manifest lives in the user's repo
	//     and `doctor` never touches user repos -- but worth
	//     surfacing so the user knows to edit it themselves.
	if inRepo := readInRepoWorkingDir(wd); inRepo != "" && inRepo != wd {
		if st, err := os.Stat(inRepo); err == nil && st.IsDir() {
			d := issue("drift", inRepo)
			d.InRepoWD = inRepo
			return d
		}
		d := issue("stale-manifest", "")
		d.InRepoWD = inRepo
		return d
	}

	// log_glob freshness check (catches a "commandem log dead-ended
	// on a stale glob" case during the audit, not at the next
	// `commandem log` call). Only meaningful for long-running
	// projects that declare log_glob; periodic projects don't
	// have one and that's fine.
	if p.LogGlob != "" {
		pattern := p.LogGlob
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(wd, pattern)
		}
		matches, _ := filepath.Glob(pattern)
		if len(matches) == 0 {
			d := issue("stale-glob", "")
			d.InRepoWD = p.LogGlob // re-use the field for the offending glob
			return d
		}
	}

	// No-remote check, LAST (a missing dir or drifted manifest outranks it).
	// A git repo with ZERO remotes exists on this machine only. The incident
	// that earned this check (2026-08-12): the Polaris->Commandem rename
	// silently dropped origin from the flagship repo itself, and a MONTH of
	// work -- the entire freeze campaign -- sat on one disk through a week of
	// app crashes before a background agent noticed. Nothing surfaced it;
	// this does. Report-only (doctor cannot invent a remote URL), and a
	// DELIBERATELY local-only project opts out the disclosed way: forge =
	// "none" in its manifest or settings.toml -- the same preference that
	// quiets the other forge-coupled surfaces (the doctor --deps pattern:
	// an opt-out is a quiet, visible skip, never a hidden default).
	if hasGitRepo(wd) && health.LoadPosture(wd).ForgeActive() && !hasGitRemote(wd) {
		return issue("no-remote", "")
	}

	return nil
}

// hasGitRepo reports whether wd is a git worktree root (.git may be a
// directory or, for linked worktrees, a file -- both count).
func hasGitRepo(wd string) bool {
	_, err := os.Stat(filepath.Join(wd, ".git"))
	return err == nil
}

// hasGitRemote shells `git remote` (which handles worktrees, includes, and
// every config subtlety) rather than parsing .git/config by hand.
func hasGitRemote(wd string) bool {
	out, err := exec.Command("git", "-C", wd, "remote").Output()
	// On ERROR, report true (= no finding): a broken git invocation must
	// not spray false "unbacked repo" warnings across the registry.
	if err != nil {
		return true
	}
	return len(strings.TrimSpace(string(out))) > 0
}

// findCandidate searches likelyParents() for a directory whose name
// matches the project (with the conventional renamePrefixes) AND
// contains a commandem.toml at its root. Returns the unambiguous
// match or "" if 0 or >1 candidates fit -- ambiguity is escalated to
// the user rather than guessed.
func findCandidate(name string) string {
	tokens := candidateNames(name, slugFromName(name))
	var hits []string
	for _, parent := range likelyParents() {
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			for _, want := range tokens {
				if lower == strings.ToLower(want) {
					full := filepath.Join(parent, e.Name())
					if hasPolarisManifest(full) {
						hits = append(hits, full)
					}
					break
				}
			}
		}
	}
	// Dedupe (different parents could land the same path via symlink).
	hits = dedupe(hits)
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// candidateNames is the set of directory basenames that might host
// project `name` (registry slug `slug`). The bare name + slug are
// always candidates; the prefixed variants cover any project-name
// prefixes configured via COMMANDEM_PROJECT_PREFIXES.
func candidateNames(name, slug string) []string {
	base := []string{name, slug}
	prefixes := renamePrefixesList()
	out := make([]string, 0, len(base)*len(prefixes))
	seen := map[string]bool{}
	for _, b := range base {
		for _, p := range prefixes {
			n := p + b
			if !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(out, n)
			}
		}
	}
	return out
}

func hasPolarisManifest(dir string) bool {
	// Only the canonical commandem.toml counts; the legacy name is retired.
	return registry.HasManifest(dir)
}

// readInRepoWorkingDir returns the in-repo commandem.toml's working_dir
// value, or "" if the manifest is missing or unreadable. Used by the
// drift detector; never errors out (a missing manifest is a normal
// state, not a problem).
func readInRepoWorkingDir(dir string) string {
	data, err := os.ReadFile(registry.ManifestPath(dir))
	if err != nil {
		return ""
	}
	var m struct {
		WorkingDir string `toml:"working_dir"`
	}
	if err := toml.Unmarshal(data, &m); err != nil {
		return ""
	}
	wd := strings.TrimSpace(m.WorkingDir)
	if wd == "" {
		return ""
	}
	// A "~/..." manifest value is idiomatic and must expand BEFORE the IsAbs
	// check: filepath.IsAbs("~/x") is FALSE, so without this the tilde path is
	// JOINED to dir, producing "/Users/me/Code/Proj/~/Code/Proj" -- a path that
	// exists nowhere, so the entry reads as permanent "stale manifest" drift
	// that doctor reports as UNFIXABLE and whose suggested fix is wrong.
	// support.ExpandHome's own contract says "apply on READ so in-memory paths
	// are ALWAYS absolute"; this read was the one that skipped it.
	// (Field 2026-09-06: Oralbiome, working_dir = "~/Code/Oralbiome".)
	wd = support.ExpandHome(wd)
	// A relative in-repo working_dir (commonly ".") means "the directory this
	// manifest lives in". Resolve it against dir so it compares equal to the
	// registry's absolute path -- otherwise a "." manifest reads as drift and
	// `doctor --apply` would set the registry back to "." (re-breaking it).
	if !filepath.IsAbs(wd) {
		wd = filepath.Clean(filepath.Join(dir, wd))
	}
	return wd
}

// patchWorkingDir rewrites just the `working_dir = "..."` line of a
// registry toml in place. Atomic via store.WriteAtomic; the rest of
// the file (including comments, ordering, schema fields commandem
// doesn't model) is preserved byte-for-byte.
func patchWorkingDir(path, newWD string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	// Store the home-collapsed form (~/...) for privacy, consistent with
	// Register; Load expands it back on read.
	out, changed := replaceWorkingDir(data, support.CollapseHome(newWD))
	if !changed {
		return fmt.Errorf("working_dir line not found in %s", path)
	}
	return store.WriteAtomic(path, out, 0o644)
}

// workingDirLineRe matches a `working_dir = "..."` assignment tolerant of
// formatting: leading indentation, any spacing/tabs around `=`, and the
// quoted value. Group 1 is everything up to and including the opening
// quote; group 2 is the current value. A full TOML parse + re-marshal
// would discard the file's comments and formatting, so a targeted
// line-rewrite (value only) is deliberately preferred here.
var workingDirLineRe = regexp.MustCompile(`(?m)^(\s*working_dir\s*=\s*")([^"]*)"`)

// replaceWorkingDir swaps the value of the first working_dir assignment in
// data with newWD, preserving the line's surrounding formatting. Pure for
// unit tests.
func replaceWorkingDir(data []byte, newWD string) ([]byte, bool) {
	loc := workingDirLineRe.FindSubmatchIndex(data)
	if loc == nil {
		return data, false
	}
	// loc[2:4] is group 1 (prefix incl. opening quote); loc[4:6] is the
	// value to replace. Rebuild: data[:valueStart] + newWD + data[valueEnd:].
	valStart, valEnd := loc[4], loc[5]
	out := make([]byte, 0, len(data)+len(newWD))
	out = append(out, data[:valStart]...)
	out = append(out, []byte(newWD)...)
	out = append(out, data[valEnd:]...)
	return out, true
}

// slugFromName mirrors the same slugging registry.Register uses so
// `commandem doctor` writes back to the right file. Keep these two in
// sync if the slugging rule changes.
func slugFromName(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var out []rune
	prevHyphen := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out = append(out, r)
			prevHyphen = false
		} else if !prevHyphen && len(out) > 0 {
			out = append(out, '-')
			prevHyphen = true
		}
	}
	for len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	return string(out)
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(s))
	for _, v := range s {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}
