package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/registry"
	gitsrc "github.com/CommandemAI/commandem/internal/sources/git"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// gateItem is one pre-deploy readiness check. blocking=true means a "fail" stops
// the deploy (unless --force); a non-blocking failure renders as an advisory
// warning. The shape is part of the `commandem deploy --json` contract.
type gateItem struct {
	Name     string `json:"name"`
	Status   string `json:"status"` // pass | fail | warn | skip
	Detail   string `json:"detail"`
	Blocking bool   `json:"blocking"`
}

// gateReady is the pure deploy decision: ready unless a BLOCKING item failed.
// Advisory (non-blocking) warnings never stop a deploy. Split out so the policy
// is unit-tested without spawning git/tests.
func gateReady(items []gateItem) bool {
	for _, it := range items {
		if it.Blocking && it.Status == "fail" {
			return false
		}
	}
	return true
}

func isTrunkBranch(b string) bool {
	switch b {
	case "main", "master", "trunk", "":
		return true
	}
	return false
}

// cmdDeploy runs the pre-deploy readiness gate, then (unless --check) executes the
// project's deploy_command. The gate composes git cleanliness (blocking), the
// project's tests via check_command (blocking), and the engineering-health audit
// (advisory) -- the "support a project all the way to deployment" step. It is
// outward-facing, so it confirms once unless --yes.
func cmdDeploy(cmd *cobra.Command, args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "commandem: deploy requires a single <project> pattern.")
		return 2
	}
	cfg, code := resolveConfig(args[0])
	if cfg == nil {
		return code
	}
	checkOnly, _ := cmd.Flags().GetBool("check")
	yes, _ := cmd.Flags().GetBool("yes")
	force, _ := cmd.Flags().GetBool("force")
	skipTests, _ := cmd.Flags().GetBool("skip-tests")
	noMonitor, _ := cmd.Flags().GetBool("no-monitor")
	history, _ := cmd.Flags().GetBool("history")
	jsonOut, _ := cmd.Flags().GetBool("json")
	envFlag, _ := cmd.Flags().GetString("env")
	rollback, _ := cmd.Flags().GetBool("rollback")
	promote, _ := cmd.Flags().GetString("promote")

	if history {
		return showDeployHistory(cfg.Name, envFlag, jsonOut, deployEnvNames(cfg))
	}

	if promote != "" {
		if envFlag != "" || rollback {
			fmt.Fprintln(os.Stderr, "commandem: --promote cannot be combined with --env or --rollback.")
			return 2
		}
		return cmdPromote(cfg, promote, force, yes, jsonOut, skipTests)
	}

	env, envErr := resolveEnvironment(*cfg, envFlag)
	if envErr != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", envErr)
		return 2
	}

	if rollback {
		return cmdRollback(cfg, env, yes, jsonOut)
	}

	items := assessReadiness(*cfg, skipTests)
	ready := gateReady(items)

	if jsonOut {
		return emitJSON(map[string]any{
			"project":     cfg.Name,
			"environment": env.Name,
			"ready":       ready,
			"gate":        items,
		})
	}

	header := fmt.Sprintf("Pre-deploy readiness for %s", cfg.Name)
	if len(cfg.Environments) > 0 {
		header += fmt.Sprintf(" (env: %s)", env.Name)
	}
	fmt.Println(header + ":")
	for _, it := range items {
		detail := ""
		if it.Detail != "" {
			detail = "  -- " + it.Detail
		}
		fmt.Printf("  %s %s%s\n", gateMark(it.Status), it.Name, detail)
	}

	if checkOnly {
		if ready {
			fmt.Println("\nReady to deploy.")
			return 0
		}
		fmt.Println("\nNot ready -- resolve the blocking item(s) above.")
		return 1
	}

	if strings.TrimSpace(env.DeployCommand) == "" {
		fmt.Fprintf(os.Stderr, "\ncommandem: %s has no deploy_command for environment %q (%s).\n"+
			"commandem: add `deploy_command = \"...\"` to that [[environment]] block and `commandem add` to re-sync.\n",
			cfg.Name, env.Name, cfg.ConfigPath)
		return 2
	}

	if !ready {
		if !force {
			fmt.Fprintln(os.Stderr, "\ncommandem: not ready -- fix the blocking item(s) above, or pass --force to deploy anyway.")
			return 1
		}
		fmt.Println("\ncommandem: gate FAILED but --force given; deploying anyway.")
	}

	if !yes {
		fmt.Printf("\nDeploy %s (%s)? runs: %s\n[y/N] ", cfg.Name, env.Name, env.DeployCommand)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Aborted.")
			return 0
		}
	}

	version := gitDescribe(cfg.WorkingDir)
	commitSHA := gitRevParseHEAD(cfg.WorkingDir)
	fmt.Printf("\ncommandem: deploying %s (%s)...\n", cfg.Name, env.Name)
	start := time.Now()
	dc := exec.Command("/bin/sh", "-c", env.DeployCommand)
	dc.Dir = cfg.WorkingDir
	dc.Stdout = os.Stdout
	dc.Stderr = os.Stderr
	dc.Stdin = os.Stdin
	runErr := dc.Run()
	elapsed := time.Since(start)

	// Receipt for every attempt (success OR failure) -- `commandem deploy --history`
	// reads these. Timestamp/duration are stamped here, not in the pure store.
	writeDeployReceipt(deployReceipt{
		TS: time.Now().UTC().Format(time.RFC3339), Project: cfg.Name, Version: version,
		Environment: env.Name, CommitSHA: commitSHA,
		OK: runErr == nil, Forced: !ready, DurationS: elapsed.Round(time.Second).Seconds(),
	})

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "\ncommandem: deploy FAILED after %s: %v\n", elapsed.Round(time.Second), runErr)
		return 1
	}
	fmt.Printf("\ncommandem: deployed %s (%s) in %s.\n", cfg.Name, env.Name, elapsed.Round(time.Second))

	// Auto-arm monitoring: an environment that declares synthetic checks is
	// VERIFIED right after ship (a real check run, not just a suggestion),
	// closing the dev -> ship -> watch loop. --no-monitor opts out.
	if !noMonitor && (len(env.Checks) > 0 || env.HealthURL != "") {
		armMonitorEnv(*cfg, env)
	}
	return 0
}

// assessReadiness runs the gate: git cleanliness + branch, tests via
// check_command, and the engineering-health audit. The git/test items are
// blocking; the rest are advisory. (Side-effecting: spawns git + the project's
// check_command; the pure pass/fail decision is gateReady.)
func assessReadiness(cfg registry.ProjectConfig, skipTests bool) []gateItem {
	var items []gateItem

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	gs := gitsrc.Fetch(ctx, []string{cfg.WorkingDir})[cfg.WorkingDir]
	if gs.Dirty {
		items = append(items, gateItem{"git clean", "fail",
			fmt.Sprintf("%d uncommitted file(s) -- commit or stash before deploying", gs.DirtyFileCount), true})
	} else {
		items = append(items, gateItem{"git clean", "pass", "working tree clean", true})
	}
	if !isTrunkBranch(gs.Branch) {
		items = append(items, gateItem{"branch", "warn",
			fmt.Sprintf("on '%s', not a trunk branch", gs.Branch), false})
	}

	switch {
	case skipTests:
		items = append(items, gateItem{"tests", "skip", "--skip-tests", true})
	case strings.TrimSpace(cfg.CheckCommand) == "":
		items = append(items, gateItem{"tests", "warn",
			"no check_command configured -- add one so deploys are test-gated", false})
	default:
		if ok, out := runSyncCheck(cfg.WorkingDir, cfg.CheckCommand); ok {
			items = append(items, gateItem{"tests", "pass", "check_command passed", true})
		} else {
			items = append(items, gateItem{"tests", "fail", "check_command failed: " + gateFirstLine(out), true})
		}
	}

	// Version being shipped (advisory): surface what `git describe` reports so an
	// untagged / past-the-last-tag / dirty deploy is at least VISIBLE. A clean
	// tag (e.g. v1.2.0) passes; a bare hash, a "-N-g<sha>" (commits past a tag),
	// or a "-dirty" suffix warns.
	if ver := gitDescribe(cfg.WorkingDir); ver != "" {
		if strings.Contains(ver, "-g") || strings.HasSuffix(ver, "-dirty") || !strings.Contains(ver, ".") {
			items = append(items, gateItem{"version", "warn", "shipping " + ver + " (not a clean tagged release)", false})
		} else {
			items = append(items, gateItem{"version", "pass", "shipping " + ver, false})
		}
	}

	// Engineering health (advisory). Skip the checks already covered above
	// (git cleanliness, trunk) so the report doesn't double-count them.
	covered := map[string]bool{"git_clean": true, "trunk_based": true}
	hp := health.RunProjectChecks(cfg)
	for _, c := range hp.Checks {
		if c.Status == health.StatusFail && !covered[c.Name] {
			items = append(items, gateItem{"health: " + c.Name, "warn", c.Message, false})
		}
	}
	return items
}

func runSyncCheck(dir, command string) (bool, string) {
	c := exec.Command("/bin/sh", "-c", command)
	c.Dir = dir
	out, err := c.CombinedOutput()
	return err == nil, string(out)
}

// gateFirstLine returns a short, single-line summary of command output for the
// gate detail (capped so a multi-thousand-line test log can't flood the report).
func gateFirstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "(no output)"
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > 200 {
		s = s[:199] + "…"
	}
	return s
}

func gateMark(status string) string {
	switch status {
	case "pass":
		return "[x]"
	case "fail":
		return "[!]"
	case "warn":
		return "[~]"
	case "skip":
		return "[-]"
	default:
		return "[ ]"
	}
}

// gitDescribe returns `git describe --tags --always --dirty` for dir (the exact
// version being shipped), or "" if git can't answer. Total: any error yields "".
func gitDescribe(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "describe", "--tags", "--always", "--dirty").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// armMonitor runs the project's synthetic checks ONCE right after a deploy, so a
// freshly-shipped service is verified rather than merely suggested. Only called
// when the project declares [[check]]s or a health_url.
// armMonitorEnv runs one environment's synthetic checks ONCE right after a
// deploy/rollback/promote to it, so a freshly-shipped target is VERIFIED
// rather than merely suggested -- the per-environment analog of the
// original single-environment armMonitor. The state key is namespaced
// "<project>:<environment>" (monitor.StateKey) ONLY when the project has
// actually declared [[environment]] blocks; a legacy project (the implicit
// "production" synthesis) keeps the plain, unnamespaced project-name key it
// has always used, so its monitor.json entry (and the attention it can
// raise) is byte-identical to before environments existed.
func armMonitorEnv(cfg registry.ProjectConfig, env registry.Environment) {
	key := cfg.Name
	if len(cfg.Environments) > 0 {
		key = monitor.StateKey(cfg.Name, env.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pm := monitor.ProjectMonitor{Name: key, HealthURL: env.HealthURL, Checks: monitorChecks(env.Checks)}
	label := cfg.Name
	if key != cfg.Name {
		label = key
	}
	fmt.Printf("commandem: verifying %s post-deploy...\n", label)
	results := monitor.CheckAll(ctx, []monitor.ProjectMonitor{pm})
	if err := monitor.MutateState(func(s *monitor.MonitorState) {
		monitor.UpdateState(s, results)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: save monitor state: %v\n", err)
	}
	for _, r := range results {
		switch r.Status {
		case monitor.StatusUp:
			fmt.Printf("  [x] up (%dms)\n", r.Latency.Milliseconds())
		case monitor.StatusDown:
			fmt.Printf("  [!] DOWN: %s\n", gateFirstLine(r.Error))
		default:
			fmt.Printf("  [~] %s\n", r.Status)
		}
	}
	fmt.Printf("commandem: keep watching with `commandem monitor %s --watch`.\n", cfg.Name)
}

// deployReceipt records one deploy for `commandem deploy --history` -- what shipped
// (version), when, whether it succeeded, and whether the gate was forced. Written
// to deploys.jsonl (append-only, capped), mirroring the agent-run receipts.
//
// Environment/CommitSHA/PromotedFrom/RolledBackFrom are additive (all
// omitempty): an OLD receipt (written before [[environment]] existed)
// decodes with Environment == "" -- EnvironmentOrDefault treats that as
// "production", so --history/--env filtering and promotion/rollback's
// own receipt lookups behave correctly against history written by an
// older commandem, with no schema_version needed (deploys.jsonl is
// append-only and never rewritten, so an old AND a new reader both just
// skip fields they don't know -- the existing additive-JSON contract
// already covers this).
type deployReceipt struct {
	TS             string  `json:"ts"`
	Project        string  `json:"project"`
	Version        string  `json:"version"`
	Environment    string  `json:"environment,omitempty"`
	CommitSHA      string  `json:"commit_sha,omitempty"`
	OK             bool    `json:"ok"`
	Forced         bool    `json:"forced"`
	DurationS      float64 `json:"duration_s"`
	PromotedFrom   string  `json:"promoted_from,omitempty"`
	RolledBackFrom string  `json:"rolled_back_from,omitempty"`
}

// EnvironmentOrDefault returns r.Environment, defaulting to "production"
// for a receipt written before [[environment]] existed.
func (r deployReceipt) EnvironmentOrDefault() string {
	if r.Environment == "" {
		return "production"
	}
	return r.Environment
}

func deploysPath() string { return support.Path("deploys.jsonl") }

func writeDeployReceipt(r deployReceipt) {
	data, err := json.Marshal(r)
	if err != nil {
		return
	}
	_ = store.AppendLineCapped(deploysPath(), data, 0o644, 2000)
}

// readDeployReceipts returns the receipts for project (all if empty), oldest
// first, capped to the last n (0 = all). Tolerant: malformed lines are skipped.
func readDeployReceipts(project string, n int) []deployReceipt {
	return readDeployReceiptsEnv(project, "", n)
}

// readDeployReceiptsEnv is readDeployReceipts with an additional optional
// environment filter (case-insensitive against EnvironmentOrDefault, so an
// old pre-environment receipt still matches "" or "production").
func readDeployReceiptsEnv(project, environment string, n int) []deployReceipt {
	data, err := os.ReadFile(deploysPath())
	if err != nil {
		return nil
	}
	var out []deployReceipt
	for _, line := range store.SplitLines(data) {
		var r deployReceipt
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		if project != "" && !strings.EqualFold(r.Project, project) {
			continue
		}
		if environment != "" && !strings.EqualFold(r.EnvironmentOrDefault(), environment) {
			continue
		}
		out = append(out, r)
	}
	if n > 0 && len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// showDeployHistory prints the recent deploy receipts for project (--json for the
// machine-readable shape). Backs `commandem deploy <pat> --history [--env NAME]`.
// deployEnvNames lists the project's declared [[environment]] names, so a
// client can tell "no deploy command" from "deploys only via --env".
func deployEnvNames(cfg *registry.ProjectConfig) []string {
	names := []string{}
	for _, e := range cfg.Environments {
		names = append(names, e.Name)
	}
	return names
}

func showDeployHistory(project, environment string, jsonOut bool, envNames []string) int {
	receipts := readDeployReceiptsEnv(project, environment, 20)
	if jsonOut {
		return emitJSON(map[string]any{"project": project, "environment": environment, "deploys": receipts, "environments": envNames})
	}
	if len(receipts) == 0 {
		if environment != "" {
			fmt.Printf("No deploys recorded for %s (env: %s) yet.\n", project, environment)
		} else {
			fmt.Printf("No deploys recorded for %s yet.\n", project)
		}
		return 0
	}
	fmt.Printf("Recent deploys for %s:\n", project)
	for _, r := range receipts {
		mark := "[x]"
		if !r.OK {
			mark = "[!]"
		}
		line := fmt.Sprintf("  %s %s  %s  (%s)", mark, r.TS, r.Version, r.EnvironmentOrDefault())
		if r.DurationS > 0 {
			line += fmt.Sprintf("  (%.0fs)", r.DurationS)
		}
		if r.Forced {
			line += "  forced"
		}
		if r.PromotedFrom != "" {
			line += "  promoted from " + r.PromotedFrom
		}
		if r.RolledBackFrom != "" {
			line += "  rolled back from " + r.RolledBackFrom
		}
		fmt.Println(line)
	}
	return 0
}
