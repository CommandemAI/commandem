package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// cmdNotify watches the attention bucket and sends macOS notifications
// when projects enter it. Standalone CLI companion to the menubar's
// built-in notifications (for SSH sessions, headless setups, or future
// Linux use). Polls snapshot.Fetch on an interval, diffs the attention
// set between ticks, and fires osascript display-notification for each
// new entry.
func cmdNotify(cmd *cobra.Command, _ []string) int {
	intervalStr, _ := cmd.Flags().GetString("interval")
	install, _ := cmd.Flags().GetBool("install")
	uninstall, _ := cmd.Flags().GetBool("uninstall")

	interval, err := time.ParseDuration(intervalStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: invalid --interval %q: %v\n", intervalStr, err)
		return 2
	}
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}

	if uninstall {
		if err := launchd.NotifyUninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: notify launchd uninstall failed: %v\n", err)
			return 1
		}
		fmt.Println("commandem: notify launchd agent removed.")
		return 0
	}
	if install {
		bin, err := os.Executable()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: cannot resolve own path: %v\n", err)
			return 1
		}
		extra := []string{"--interval", interval.String()}
		if err := launchd.NotifyInstall(bin, extra); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: notify launchd install failed: %v\n", err)
			return 1
		}
		plist, _ := launchd.NotifyPlistPath()
		fmt.Printf("commandem: notify launchd agent installed (%s).\n", plist)
		fmt.Println("commandem: it starts at login and restarts if it exits.")
		fmt.Println("commandem: undo with `commandem notify --uninstall`.")
		return 0
	}

	// The directive-sync check runs on the SAME already-installable notify
	// watcher, but as its OWN goroutine/ticker -- never folded into
	// runNotifyWatcher's loop -- so this addition can never change that
	// function's tested attention-diff behavior (see directivesync_test.go
	// for the directive-sync behavior itself).
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// Binary-swap watchdog (roadmap Mission m-95821360): notify is
	// launchd-installable (KeepAlive, like daemon/stream), so a stale
	// binary would otherwise keep sending stale-attention notifications
	// indefinitely after an install. No HTTP server here, so a plain
	// clean exit (no extended grace) is enough.
	startBinaryWatch(ctx, cancel, "notify", "", "", nil)
	go runDirectiveSyncWatcher(ctx, interval, sendNotification)
	return runNotifyWithOwnedWatcher(ctx, func(watcherCtx context.Context) {
		runOwnedReminderWatcher(watcherCtx, interval, agentreminders.Default(), ownedReminderOwnership, ownedReminderNotificationSender(watcherCtx), time.Now)
	}, func(attentionCtx context.Context) int {
		return runNotifyWatcher(attentionCtx, interval, snapshot.Fetch, sendNotification)
	})
}

// runDirectiveSyncWatcher runs checkDirectiveSync on the SAME interval as
// the attention watcher, for as long as `commandem notify` runs (including
// its --install launchd job). The `directive_sync` preference's "ask"/
// "auto" behavior needs a running process to ever notice a directives.md
// edit; this reuses the already-installable notify surface rather than
// inventing a new daemon. Runs once immediately (so an already-pending
// directive change surfaces without waiting a full interval), then on
// every tick until ctx is cancelled. Best-effort: an error is logged and
// the loop continues -- a transient registry/directives read failure must
// never kill the attention watcher running alongside it.
func runDirectiveSyncWatcher(ctx context.Context, interval time.Duration, send notifySender) {
	if err := checkDirectiveSync(send); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: directive-sync check: %v\n", err)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := checkDirectiveSync(send); err != nil {
				fmt.Fprintf(os.Stderr, "commandem: directive-sync check: %v\n", err)
			}
		}
	}
}

// notifyFetcher abstracts snapshot.Fetch so tests can inject a stub.
type notifyFetcher func(ctx context.Context) (*snapshot.Snapshot, error)

// notifySender abstracts the macOS notification call so tests can
// verify without spawning osascript.
type notifySender func(project, reason string) error

// runNotifyLoop is the core polling loop, extracted from cmdNotify so
// it can be tested with injected fetcher and sender. Returns the exit
// code. Creates its own signal context for standalone use. verbLabel
// names the caller in the binary-swap watchdog's stderr line (today's
// only caller is `commandem slack --watch`, also launchd-installable via
// `launchd.SlackInstall` -- the same stale-binary exposure as notify/daemon).
func runNotifyLoop(interval time.Duration, fetch notifyFetcher, send notifySender, verbLabel string) int {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	startBinaryWatch(ctx, cancel, verbLabel, "", "", nil)
	return runNotifyWatcher(ctx, interval, fetch, send)
}

// runNotifyWatcher runs the attention notification watcher. Blocks
// until ctx is cancelled. Accepts an external context so it can be
// embedded in a consolidated daemon process alongside other subsystems.
// Returns the exit code (0 on clean shutdown, 1 on initial snapshot
// failure).
func runNotifyWatcher(ctx context.Context, interval time.Duration, fetch notifyFetcher, send notifySender) int {
	fmt.Fprintf(os.Stderr, "commandem: notify watcher started (interval=%s). Ctrl-C to stop.\n", interval)

	// Initial snapshot: seed the attention set so we only notify on
	// transitions (not everything already in attention at startup).
	snap, err := fetch(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: initial snapshot failed: %v\n", err)
		return 1
	}
	// stateWarned: a corrupt state.json silently turns muting off, so the
	// watcher would re-notify about acked projects forever. Warn once
	// (not every tick) so the cause is diagnosable without flooding.
	stateWarned := false
	warnStateOnce := func(e error) {
		if e != nil && !stateWarned {
			fmt.Fprintf(os.Stderr, "commandem: warning: state load failed; acks/snoozes disabled until fixed: %v\n", e)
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
			fmt.Fprintln(os.Stderr, "commandem: notify watcher stopped.")
			return 0
		case <-ticker.C:
			next, ferr := fetch(ctx)
			if ferr != nil {
				if ctx.Err() != nil {
					return 0
				}
				fmt.Fprintf(os.Stderr, "commandem: snapshot error: %v (retry next tick)\n", ferr)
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
				serr := send(name, reason)
				interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "attention", notificationSurface(), serr)
				if serr != nil {
					fmt.Fprintf(os.Stderr, "commandem: notification failed for %s: %v\n", name, serr)
				}
			}

			// Log projects that left attention (no notification).
			for name := range last {
				if _, still := cur[name]; !still {
					fmt.Fprintf(os.Stderr, "commandem: %s left attention\n", name)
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
// Reuses projectStateSummary (the same text shown in `commandem status`).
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

// sendNotification fires a desktop notification for a project that entered
// attention. The OS-specific implementation lives in notify_darwin.go
// (osascript) and notify_linux.go (notify-send), so this verb stays
// OS-agnostic.
