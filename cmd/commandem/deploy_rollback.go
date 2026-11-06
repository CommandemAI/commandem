package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// latestTwoSuccessful returns the two most recent SUCCESSFUL receipts from
// receipts (assumed oldest-first, the order readDeployReceiptsEnv returns):
// current (the most recent) and previous (the one before it) -- what
// `deploy --rollback` rolls FROM and TO. previous is nil if fewer than two
// successful deploys exist ("nothing to roll back to").
func latestTwoSuccessful(receipts []deployReceipt) (current, previous *deployReceipt) {
	var ok []deployReceipt
	for _, r := range receipts {
		if r.OK {
			ok = append(ok, r)
		}
	}
	n := len(ok)
	if n == 0 {
		return nil, nil
	}
	if n == 1 {
		return &ok[0], nil
	}
	return &ok[n-1], &ok[n-2]
}

// rollbackCaveat is the unconditional (never suppressed by --yes) honesty
// disclosure CLAUDE.md's "finish the work honestly" directive requires for
// rollback: commandem cannot know whether a database migration or other
// side effect since the prior deploy is reversible, so it says so every
// time rather than implying a rollback is a full undo.
func rollbackCaveat(command, commitSHA, version string) string {
	return fmt.Sprintf(
		"commandem: rollback re-runs %s for commit %s (version %s). It does NOT undo\n"+
			"commandem: database migrations, queued jobs, or any other side effect from\n"+
			"commandem: deploys since then -- verify those separately.\n",
		command, shortSHA(commitSHA), version)
}

// cmdRollback implements `deploy <pat> --env NAME --rollback` (owner
// decision 2026-10-28 §4-5): env.RollbackCommand if declared, else
// re-deploying the previous successful receipt's commit via
// env.DeployCommand -- in a throwaway worktree at that exact commit when
// HEAD has moved on, never by checking out the primary working_dir.
func cmdRollback(cfg *registry.ProjectConfig, env registry.Environment, yes, jsonOut bool) int {
	if jsonOut && !yes {
		fmt.Fprintln(os.Stderr, "commandem: --rollback --json requires --yes (no interactive prompt in JSON mode).")
		return 2
	}

	receipts := readDeployReceiptsEnv(cfg.Name, env.Name, 0)
	current, previous := latestTwoSuccessful(receipts)
	if previous == nil {
		fmt.Fprintf(os.Stderr, "commandem: nothing to roll back to -- %s (%s) has fewer than two successful deploys recorded.\n", cfg.Name, env.Name)
		return 1
	}

	usingRollbackCmd := strings.TrimSpace(env.RollbackCommand) != ""
	command := env.RollbackCommand
	if !usingRollbackCmd {
		command = env.DeployCommand
		if strings.TrimSpace(command) == "" {
			fmt.Fprintf(os.Stderr, "commandem: %s has neither rollback_command nor deploy_command for environment %q -- nothing to run.\n", cfg.Name, env.Name)
			return 2
		}
	}
	if !usingRollbackCmd && strings.TrimSpace(previous.CommitSHA) == "" {
		fmt.Fprintf(os.Stderr, "commandem: rollback unavailable -- previous successful deploy %q has no recorded commit SHA. Configure an explicit rollback_command for provider-managed rollbacks; current HEAD cannot stand in for the historical deploy.\n", previous.Version)
		return 1
	}

	caveat := rollbackCaveat(command, previous.CommitSHA, previous.Version)
	fmt.Fprint(os.Stderr, caveat)

	var wt *worktree.Worktree
	var missingFiles []string
	if !usingRollbackCmd {
		headSHA := gitRevParseHEAD(cfg.WorkingDir)
		needsWorktree := previous.CommitSHA != "" && headSHA != previous.CommitSHA
		if needsWorktree {
			// Refuse BEFORE anything runs if a declared rollback_copy_files
			// entry doesn't exist -- checked against the PRIMARY working_dir,
			// before any worktree is even created.
			for _, f := range env.RollbackCopyFiles {
				if _, err := os.Stat(filepath.Join(cfg.WorkingDir, f)); err != nil {
					missingFiles = append(missingFiles, f)
				}
			}
			if len(missingFiles) > 0 {
				fmt.Fprintf(os.Stderr, "commandem: rollback refused -- rollback_copy_files declares %s, missing from %s: %s.\n",
					strings.Join(env.RollbackCopyFiles, ", "), cfg.WorkingDir, strings.Join(missingFiles, ", "))
				return 1
			}
		}

		if !yes {
			fmt.Printf("\nRoll back %s (%s)? ships commit %s (previous: %s), runs: %s\n",
				cfg.Name, env.Name, shortSHA(previous.CommitSHA), previous.Version, command)
			if needsWorktree {
				fmt.Printf("  (HEAD has moved on -- this creates a THROWAWAY worktree at that exact\n" +
					"   commit; the primary checkout is never touched; the worktree is removed\n" +
					"   when the rollback finishes.)\n")
				if len(env.RollbackCopyFiles) > 0 {
					fmt.Printf("  copies into the worktree first: %s\n", strings.Join(env.RollbackCopyFiles, ", "))
				}
			}
			fmt.Print("[y/N] ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
				fmt.Println("Aborted.")
				return 0
			}
		}

		if needsWorktree {
			var err error
			wt, err = worktree.CreateAt(cfg.WorkingDir, "rollback-"+env.Name, time.Now().Format("20060102150405"), previous.CommitSHA)
			if err != nil {
				fmt.Fprintf(os.Stderr, "commandem: create rollback worktree: %v\n", err)
				return 1
			}
			defer func() { _ = wt.Discard() }()
			fmt.Printf("commandem: rolling back %s (%s) in a throwaway worktree %s...\n", cfg.Name, env.Name, wt.Dir)
			for _, f := range env.RollbackCopyFiles {
				if err := copyFile(filepath.Join(cfg.WorkingDir, f), filepath.Join(wt.Dir, f)); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: copy %s into rollback worktree: %v\n", f, err)
					return 1
				}
			}
		}
	} else if !yes {
		fmt.Printf("\nRoll back %s (%s)? runs: %s\n[y/N] ", cfg.Name, env.Name, command)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Println("Aborted.")
			return 0
		}
	}

	runDir := cfg.WorkingDir
	if wt != nil {
		runDir = wt.Dir
	}

	start := time.Now()
	dc := exec.Command("/bin/sh", "-c", command)
	dc.Dir = runDir
	dc.Stdout = os.Stdout
	dc.Stderr = os.Stderr
	dc.Stdin = os.Stdin
	runErr := dc.Run()
	elapsed := time.Since(start)

	receipt := deployReceipt{
		TS: time.Now().UTC().Format(time.RFC3339), Project: cfg.Name, Environment: env.Name,
		Version: previous.Version, CommitSHA: previous.CommitSHA,
		OK: runErr == nil, DurationS: elapsed.Round(time.Second).Seconds(),
		RolledBackFrom: current.Version,
	}
	if usingRollbackCmd {
		// rollback_command hands off to an external system (vercel/fly/...)
		// that manages its own target commit -- commandem has no exact
		// commit to attribute, so it records what it DOES know (the
		// previous version label) and leaves CommitSHA unset rather than
		// fabricate one.
		receipt.CommitSHA = ""
	}
	writeDeployReceipt(receipt)

	if jsonOut {
		return emitJSON(map[string]any{
			"project": cfg.Name, "environment": env.Name, "ok": runErr == nil,
			"rolled_back_from": current.Version, "commit_sha": receipt.CommitSHA,
			"duration_s": receipt.DurationS,
		})
	}

	if runErr != nil {
		fmt.Fprintf(os.Stderr, "\ncommandem: rollback FAILED after %s: %v\n", elapsed.Round(time.Second), runErr)
		return 1
	}
	fmt.Printf("\ncommandem: rolled back %s (%s) in %s.\n", cfg.Name, env.Name, elapsed.Round(time.Second))
	armMonitorEnv(*cfg, env)
	return 0
}
