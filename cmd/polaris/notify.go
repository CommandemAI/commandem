package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/example-org/private-repo/internal/snapshot"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/example-org/private-repo/internal/launchd"
	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/rules"
)

// cmdNotify watches the attention bucket and sends macOS notifications
// when projects enter it. Standalone CLI companion to the menubar's
// built-in notifications (for SSH sessions, headless setups, or future
// Linux use). Polls snapshot.Fetch on an interval, diffs the attention
// set between ticks, and fires osascript display-notification for each
// new entry.
func cmdNotify(args []string) int {
	flagSet := flag.NewFlagSet("notify", flag.ContinueOnError)
	flagSet.Usage = func() {
		fmt.Fprintln(flagSet.Output(),
			"Usage: polaris notify [--interval 30s] [--install] [--uninstall]")
		fmt.Fprintln(flagSet.Output(),
			"  Watch the attention bucket and send macOS notifications when")
		fmt.Fprintln(flagSet.Output(),
			"  projects enter it. Runs until SIGINT/SIGTERM.")
		flagSet.PrintDefaults()
	}
	interval := flagSet.Duration("interval", 30*time.Second,
		"Polling interval (floor 5s).")
	install := flagSet.Bool("install", false,
		"Install a launchd agent so the notifier runs at login, then exit.")
	uninstall := flagSet.Bool("uninstall", false,
		"Remove the notifier launchd agent, then exit.")
	if err := flagSet.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *interval < 5*time.Second {
		*interval = 5 * time.Second
	}

	if *uninstall {
		if err := launchd.NotifyUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: notify launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("polaris: notify launchd agent removed.")
		return 0
	}
	if *install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "polaris: cannot resolve own path: %v\n", err)
			return 1
		}
		extra := []string{"--interval", interval.String()}
		if err := launchd.NotifyInstall(bin, extra); err != nil {
			fmt.Fprintf(os.Stderr, "polaris: notify launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.NotifyPlistPath()
		fmt.Printf("polaris: notify launchd agent installed (%s).\n", plist)
		fmt.Println("polaris: it starts at login and restarts if it exits.")
		fmt.Println("polaris: undo with `polaris notify --uninstall`.")
		return 0
	}

	return runNotifyLoop(*interval, snapshot.Fetch, sendNotification)
}

// notifyFetcher abstracts snapshot.Fetch so tests can inject a stub.
type notifyFetcher func(ctx context.Context) (*snapshot.Snapshot, error)

// notifySender abstracts the macOS notification call so tests can
// verify without spawning osascript.
type notifySender func(project, reason string) error

// runNotifyLoop is the core polling loop, extracted from cmdNotify so
// it can be tested with injected fetcher and sender. Returns the exit
// code. Creates its own signal context for standalone use.
func runNotifyLoop(interval time.Duration, fetch notifyFetcher, send notifySender) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return runNotifyWatcher(ctx, interval, fetch, send)
}

// runNotifyWatcher runs the attention notification watcher. Blocks
// until ctx is cancelled. Accepts an external context so it can be
// embedded in a consolidated daemon process alongside other subsystems.
// Returns the exit code (0 on clean shutdown, 1 on initial snapshot
// failure).
func runNotifyWatcher(ctx context.Context, interval time.Duration, fetch notifyFetcher, send notifySender) int {
	fmt.Fprintf(os.Stderr, "polaris: notify watcher started (interval=%s). Ctrl-C to stop.\n", interval)

	// Initial snapshot: seed the attention set so we only notify on
	// transitions (not everything already in attention at startup).
	snap, err := fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "polaris: initial snapshot failed: %v\n", err)
		return 1
	}
	// stateWarned: a corrupt state.json silently turns muting off, so the
	// watcher would re-notify about acked projects forever. Warn once
	// (not every tick) so the cause is diagnosable without flooding.
	stateWarned := false
	warnStateOnce := func(e error) {
		if e != nil && !stateWarned {
			fmt.Fprintf(os.Stderr, "polaris: warning: state load failed; acks/snoozes disabled until fixed: %v\n", e)
			stateWarned = true
		}
	}
	state, serr := loadState()
	warnStateOnce(serr)
	if state == nil {
		state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	last := attentionSet(snap.Projects, state, time.Now())

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stderr, "polaris: notify watcher stopped.")
			return 0
		case <-ticker.C:
			next, ferr := fetch(ctx)
			if ferr != nil {
				if ctx.Err() != nil {
					return 0
				}
				fmt.Fprintf(os.Stderr, "polaris: snapshot error: %v (retry next tick)\n", ferr)
				continue
			}
			var lerr error
			state, lerr = loadState()
			warnStateOnce(lerr)
			if state == nil {
				state = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
			}
			cur := attentionSet(next.Projects, state, time.Now())
			curProjects := projectMap(next.Projects)

			// Notify for each project that newly entered attention.
			// Focus suppression: if a focus session is active,
			// suppress notifications for non-focused projects.
			focused := ActiveFocus()
			for name := range cur {
				if _, was := last[name]; was {
					continue // stable; no re-notification
				}
				if focused != "" && name != focused {
					log.Debugf("notify: suppressed %s (focus active on %s)", name, focused)
					continue
				}
				reason := notifyReason(curProjects, name)
				if serr := send(name, reason); serr != nil {
					fmt.Fprintf(os.Stderr, "polaris: notification failed for %s: %v\n", name, serr)
				}
			}

			// Log projects that left attention (no notification).
			for name := range last {
				if _, still := cur[name]; !still {
					fmt.Fprintf(os.Stderr, "polaris: %s left attention\n", name)
				}
			}

			last = cur
		}
	}
}

// projectMap builds a name -> Project lookup from a project slice.
func projectMap(projects []project.Project) map[string]project.Project {
	m := make(map[string]project.Project, len(projects))
	for _, p := range projects {
		m[p.Name] = p
	}
	return m
}

// notifyReason derives a short reason string for the notification body.
// Reuses projectStateSummary (the same text shown in `polaris status`).
func notifyReason(projects map[string]project.Project, name string) string {
	p, ok := projects[name]
	if !ok {
		return "needs attention"
	}
	summary := projectStateSummary(p)
	suggestion := rules.Suggest(p)
	if suggestion != "" && suggestion != "no action suggested" {
		return summary + " -- " + suggestion
	}
	return summary
}

// sendNotification fires a macOS notification via osascript. The same
// mechanism the menubar uses (PolarisStream.swift notifyAttention).
func sendNotification(projectName, reason string) error {
	body := projectName + ": " + reason
	escaped := escapeAppleScript(body)
	script := fmt.Sprintf(`display notification "%s" with title "Polaris"`, escaped)
	cmd := exec.Command("osascript", "-e", script)
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}

// escapeAppleScript escapes a string for embedding in an AppleScript
// double-quoted literal: backslashes then double-quotes.
func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
