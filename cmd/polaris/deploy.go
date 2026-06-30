package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/health"
	"github.com/example-org/private-repo/internal/registry"
	gitsrc "github.com/example-org/private-repo/internal/sources/git"
)

// gateItem is one pre-deploy readiness check. blocking=true means a "fail" stops
// the deploy (unless --force); a non-blocking failure renders as an advisory
// warning. The shape is part of the `polaris deploy --json` contract.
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
		fmt.Fprintln(os.Stderr, "polaris: deploy requires a single <project> pattern.")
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
	jsonOut, _ := cmd.Flags().GetBool("json")

	items := assessReadiness(*cfg, skipTests)
	ready := gateReady(items)

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name,
			"ready":   ready,
			"gate":    items,
		})
	}

	fmt.Printf("Pre-deploy readiness for %s:\n", cfg.Name)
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

	if strings.TrimSpace(cfg.DeployCommand) == "" {
		fmt.Fprintf(os.Stderr, "\npolaris: %s has no deploy_command in its manifest (%s).\n"+
			"polaris: add `deploy_command = \"...\"` and `polaris add` to re-sync.\n", cfg.Name, cfg.ConfigPath)
		return 2
	}

	if !ready {
		if !force {
			fmt.Fprintln(os.Stderr, "\npolaris: not ready -- fix the blocking item(s) above, or pass --force to deploy anyway.")
			return 1
		}
		fmt.Println("\npolaris: gate FAILED but --force given; deploying anyway.")
	}

	if !yes {
		fmt.Printf("\nDeploy %s? runs: %s\n[y/N] ", cfg.Name, cfg.DeployCommand)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Aborted.")
			return 0
		}
	}

	fmt.Printf("\npolaris: deploying %s...\n", cfg.Name)
	start := time.Now()
	dc := exec.Command("/bin/sh", "-c", cfg.DeployCommand)
	dc.Dir = cfg.WorkingDir
	dc.Stdout = os.Stdout
	dc.Stderr = os.Stderr
	dc.Stdin = os.Stdin
	if err := dc.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "\npolaris: deploy FAILED after %s: %v\n", time.Since(start).Round(time.Second), err)
		return 1
	}
	fmt.Printf("\npolaris: deployed %s in %s.\n", cfg.Name, time.Since(start).Round(time.Second))

	// Auto-arm monitoring: a project that declares synthetic checks gets watched
	// right after ship, closing the dev -> ship -> watch loop.
	if len(cfg.Checks) > 0 || cfg.HealthURL != "" {
		fmt.Printf("polaris: watch the deploy with `polaris monitor %s --watch`.\n", cfg.Name)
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
