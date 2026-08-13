package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/gitguard"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/spf13/cobra"
)

// cmdGitguard watches the registered repos' git METADATA (shared config +
// every index, worktrees included) and durably logs each out-of-band change
// with a content/key diff and a process snapshot -- the sentinel half of the
// 2026-08-13 git-metadata corruption postmortem (the hook-env GIT_DIR leak;
// see scripts/git-hooks/pre-push). The fix closed the known writers; this
// makes any RECURRENCE name its writer instead of costing another forensic
// session. Opt-in by design: it runs only while you run it (the notify/
// runner discipline -- never a self-starting daemon).
func cmdGitguard(cmd *cobra.Command, args []string) int {
	interval, _ := cmd.Flags().GetString("interval")
	once, _ := cmd.Flags().GetBool("once")
	iv, err := time.ParseDuration(interval)
	if err != nil || iv < time.Second {
		iv = 2 * time.Second
	}

	configs, err := registry.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: loading registry: %v\n", err)
		return 1
	}
	if len(args) > 0 {
		p, code := resolveProject(args[0])
		if code != 0 {
			return code
		}
		var kept []registry.ProjectConfig
		for _, c := range configs {
			if c.Name == p.Name {
				kept = append(kept, c)
			}
		}
		configs = kept
	}

	var targets []gitguard.Target
	repos := 0
	for _, c := range configs {
		if c.WorkingDir == "" {
			continue
		}
		ts, err := gitguard.Targets(c.Name, c.WorkingDir)
		if err != nil {
			continue // not a git repo (or unreadable); quiet skip
		}
		repos++
		targets = append(targets, ts...)
	}
	if len(targets) == 0 {
		fmt.Fprintln(os.Stderr, "commandem: no git repos to watch (registry empty, or pattern matched none)")
		return 1
	}

	logPath := filepath.Join(support.Dir(), "gitguard.log")
	states := make([]gitguard.State, len(targets))
	for i, t := range targets {
		states[i] = gitguard.Observe(t)
	}
	fmt.Printf("gitguard: watching %d metadata files across %d repos (interval %s)\n",
		len(targets), repos, iv)
	fmt.Printf("gitguard: log %s\n", logPath)
	if once {
		// Baseline mode (also the e2e seam): record what would be watched.
		for _, t := range targets {
			fmt.Printf("baseline repo=%s kind=%s path=%s\n", t.Repo, t.Kind, t.Path)
		}
		return 0
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	tick := time.NewTicker(iv)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Println("gitguard: stopped")
			return 0
		case <-tick.C:
		}
		for i, t := range targets {
			cur := gitguard.Observe(t)
			if !gitguard.Changed(states[i], cur) {
				continue
			}
			line := time.Now().UTC().Format(time.RFC3339) + " " +
				gitguard.DescribeChange(t, states[i], cur)
			procs := gitProcessSnapshot()
			if procs != "" {
				line += " procs[" + procs + "]"
			}
			states[i] = cur
			fmt.Fprintln(os.Stderr, "gitguard: "+line)
			_ = store.AppendLine(logPath, []byte(line+"\n"), 0o644)
		}
	}
}

// gitProcessSnapshot lists the currently-running git-adjacent processes
// (git, claude, commandem, swift, pre-commit) -- the "who was alive at the
// moment of the write" evidence the postmortem lacked. Bounded and
// best-effort: an empty result is fine.
func gitProcessSnapshot() string {
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		return ""
	}
	var kept []string
	for _, l := range strings.Split(string(out), "\n") {
		ll := strings.ToLower(l)
		if strings.Contains(ll, "git") || strings.Contains(ll, "claude") ||
			strings.Contains(ll, "commandem") || strings.Contains(ll, "swift") ||
			strings.Contains(ll, "pre-commit") {
			l = strings.TrimSpace(l)
			if len(l) > 160 {
				l = l[:160]
			}
			kept = append(kept, l)
			if len(kept) >= 12 {
				break
			}
		}
	}
	return strings.Join(kept, " ;; ")
}
