package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// defaultPromoteWindow is the built-in fallback when neither the source
// environment nor the machine-wide preference declares one.
const defaultPromoteWindow = 24 * time.Hour

// parsePromoteSpec splits "A->B" (the only syntax `--promote` accepts) into
// its two environment names. Environment names are validated elsewhere to
// never contain "->" themselves (registry.Validate), so a single split is
// unambiguous.
func parsePromoteSpec(spec string) (a, b string, err error) {
	parts := strings.Split(spec, "->")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("--promote wants \"A->B\" (e.g. staging->production), got %q", spec)
	}
	a = strings.TrimSpace(parts[0])
	b = strings.TrimSpace(parts[1])
	if a == "" || b == "" {
		return "", "", fmt.Errorf("--promote wants \"A->B\" with both names non-empty, got %q", spec)
	}
	if strings.EqualFold(a, b) {
		return "", "", fmt.Errorf("--promote source and target must differ, got %q twice", a)
	}
	return a, b, nil
}

// resolvePromoteWindow is how long a successful deploy to env stays
// eligible to promote FROM: env's own promote_window if set, else the
// machine-wide promote_window_default preference, else defaultPromoteWindow.
func resolvePromoteWindow(env registry.Environment) (time.Duration, error) {
	if env.PromoteWindow != "" {
		d, err := time.ParseDuration(env.PromoteWindow)
		if err != nil {
			return 0, fmt.Errorf("environment %q has an invalid promote_window %q: %w", env.Name, env.PromoteWindow, err)
		}
		return d, nil
	}
	prefs, err := support.LoadPreferences()
	if err == nil && prefs.PromoteWindowDefault != "" {
		if d, err := time.ParseDuration(prefs.PromoteWindowDefault); err == nil {
			return d, nil
		}
	}
	return defaultPromoteWindow, nil
}

// latestSuccessfulReceipt returns the most recent OK receipt from receipts
// (any order; it scans for the one with the latest position among OK==true
// entries -- callers pass an already environment-filtered, oldest-first
// slice from readDeployReceiptsEnv, so "most recent" is simply the last
// match). Returns nil if none succeeded.
func latestSuccessfulReceipt(receipts []deployReceipt) *deployReceipt {
	for i := len(receipts) - 1; i >= 0; i-- {
		if receipts[i].OK {
			return &receipts[i]
		}
	}
	return nil
}

// cmdPromote implements `deploy <pat> --promote A->B` (owner decision
// 2026-10-28 #2): ships the EXACT commit already validated on A to B,
// never a fresh build from current HEAD, which may have drifted since A
// was validated.
func cmdPromote(cfg *registry.ProjectConfig, spec string, force, yes, jsonOut, skipTests bool) int {
	if jsonOut && !yes {
		fmt.Fprintln(os.Stderr, "commandem: --promote --json requires --yes (no interactive prompt in JSON mode).")
		return 2
	}

	aName, bName, err := parsePromoteSpec(spec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	envA, err := resolveNamedEnvironment(*cfg, aName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	envB, err := resolveNamedEnvironment(*cfg, bName)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}

	// 1. A successful receipt for A must exist.
	receiptsA := readDeployReceiptsEnv(cfg.Name, envA.Name, 0)
	latestA := latestSuccessfulReceipt(receiptsA)
	if latestA == nil {
		fmt.Fprintf(os.Stderr, "commandem: no successful deploy to %q recorded for %s -- nothing to promote.\n", envA.Name, cfg.Name)
		return 1
	}

	// 2. HEAD must be EXACTLY the commit validated on A -- promotion ships
	// what was validated, never a fresh build. Not force-overridable: this
	// is a correctness invariant (the "promoted" commit must be the
	// VALIDATED one), not a risk the operator can choose to accept.
	headSHA := gitRevParseHEAD(cfg.WorkingDir)
	if latestA.CommitSHA == "" || headSHA != latestA.CommitSHA {
		fmt.Fprintf(os.Stderr,
			"commandem: %s's last successful deploy to %q was %s; HEAD is %s.\n"+
				"commandem: check out %s (or re-validate %s at HEAD) before promoting.\n",
			cfg.Name, envA.Name, shortSHA(latestA.CommitSHA), shortSHA(headSHA), shortSHA(latestA.CommitSHA), envA.Name)
		return 1
	}

	// 3. The successful receipt must be within the promotion window.
	window, err := resolvePromoteWindow(envA)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 2
	}
	deployedAt, parseErr := time.Parse(time.RFC3339, latestA.TS)
	windowExpired := parseErr != nil || time.Since(deployedAt) > window
	if windowExpired {
		age := "unknown"
		if parseErr == nil {
			age = time.Since(deployedAt).Round(time.Minute).String()
		}
		msg := fmt.Sprintf("commandem: %s's last successful deploy to %q was %s ago (window %s) -- re-deploy staging or widen promote_window.\n",
			cfg.Name, envA.Name, age, window)
		if !force {
			fmt.Fprint(os.Stderr, msg)
			return 1
		}
		fmt.Fprint(os.Stderr, strings.TrimSuffix(msg, "\n")+" -- OVERRIDDEN by --force.\n")
	}

	// 4. All of A's checks must be passing on their latest run. This
	// requirement can NOT be disabled (owner decision): a source
	// environment with NO checks declared at all is refused outright,
	// never treated as "no checks = passing" -- --force does not apply
	// here. A DECLARED check that is currently failing/unknown IS
	// force-overridable (a transient condition the operator can accept).
	checksDeclared := envA.HealthURL != "" || len(envA.Checks) > 0
	if !checksDeclared {
		fmt.Fprintf(os.Stderr,
			"commandem: %s declares no checks on %q -- promotion requires at least one health_url or\n"+
				"commandem: [[environment.check]] there so there's something to verify before shipping to %q.\n"+
				"commandem: this cannot be bypassed with --force.\n",
			cfg.Name, envA.Name, envB.Name)
		return 1
	}
	ms := monitor.LoadState()
	ps, hasState := ms.Projects[monitor.StateKey(cfg.Name, envA.Name)]
	checksPassing := hasState && ps.CurrentStatus == monitor.StatusUp
	if !checksPassing {
		reason := "has never been checked (run `commandem monitor " + cfg.Name + " --env " + envA.Name + "` first)"
		if hasState {
			reason = fmt.Sprintf("is %s", ps.CurrentStatus)
		}
		msg := fmt.Sprintf("commandem: %s's %q checks are not passing on their latest run (%s).\n", cfg.Name, envA.Name, reason)
		if !force {
			fmt.Fprint(os.Stderr, msg)
			return 1
		}
		fmt.Fprint(os.Stderr, strings.TrimSuffix(msg, "\n")+" -- OVERRIDDEN by --force.\n")
	}

	// 5. B's own normal readiness gate (git clean, tests, health, version --
	// identical to an ordinary `deploy --env B`).
	items := assessReadiness(*cfg, skipTests)
	ready := gateReady(items)
	if !ready {
		if !force {
			fmt.Fprintln(os.Stderr, "\ncommandem: not ready to promote to "+envB.Name+" -- fix the blocking item(s) below, or pass --force.")
			for _, it := range items {
				detail := ""
				if it.Detail != "" {
					detail = "  -- " + it.Detail
				}
				fmt.Fprintf(os.Stderr, "  %s %s%s\n", gateMark(it.Status), it.Name, detail)
			}
			return 1
		}
		fmt.Println("commandem: gate FAILED but --force given; promoting anyway.")
	}
	if strings.TrimSpace(envB.DeployCommand) == "" {
		fmt.Fprintf(os.Stderr, "commandem: %s has no deploy_command for environment %q.\n", cfg.Name, envB.Name)
		return 2
	}

	if !yes {
		fmt.Printf("\nPromote %s (%s, up %s) -> %s? runs: %s\n[y/N] ",
			envA.Name, shortSHA(latestA.CommitSHA), time.Since(deployedAt).Round(time.Minute), envB.Name, envB.DeployCommand)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Aborted.")
			return 0
		}
	}

	version := gitDescribe(cfg.WorkingDir)
	fmt.Printf("\ncommandem: promoting %s (%s) -> %s (%s)...\n", cfg.Name, envA.Name, cfg.Name, envB.Name)
	start := time.Now()
	dc := exec.Command("/bin/sh", "-c", envB.DeployCommand)
	dc.Dir = cfg.WorkingDir
	dc.Stdout = os.Stdout
	dc.Stderr = os.Stderr
	dc.Stdin = os.Stdin
	runErr := dc.Run()
	elapsed := time.Since(start)

	writeDeployReceipt(deployReceipt{
		TS: time.Now().UTC().Format(time.RFC3339), Project: cfg.Name, Version: version,
		Environment: envB.Name, CommitSHA: headSHA,
		OK: runErr == nil, Forced: !ready || windowExpired || !checksPassing,
		DurationS: elapsed.Round(time.Second).Seconds(), PromotedFrom: envA.Name,
	})

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "\ncommandem: promote FAILED after %s: %v\n", elapsed.Round(time.Second), runErr)
		return 1
	}
	fmt.Printf("\ncommandem: promoted %s -> %s in %s.\n", envA.Name, envB.Name, elapsed.Round(time.Second))
	if len(envB.Checks) > 0 || envB.HealthURL != "" {
		armMonitorEnv(*cfg, envB)
	}
	return 0
}
