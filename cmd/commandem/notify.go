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
	"github.com/CommandemAI/commandem/internal/deployalert"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/launchd"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/outbox"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/support"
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
	go runDirectiveSyncWatcher(ctx, interval, outboxSender(outbox.KindDirectiveSync, "notifications"))
	return runNotifyWithOwnedWatcher(ctx, func(watcherCtx context.Context) {
		runOwnedReminderWatcher(watcherCtx, interval, agentreminders.Default(), ownedReminderOwnership, quietUnlessInterruptsAll(ownedReminderNotificationSender(watcherCtx)), time.Now)
	}, func(attentionCtx context.Context) int {
		return runNotifyWatcherGated(attentionCtx, interval, snapshot.Fetch, sendNotification, prefInterruptGate)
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
	return runNotifyWatcherGated(ctx, interval, fetch, send, nil)
}

// interruptGate decides whether a project that just entered attention may
// raise an interrupting banner. nil allows everything (the tested legacy
// behavior of runNotifyWatcher itself).
type interruptGate func(p project.Project) bool

// prefInterruptGate is the production gate: with the default `interrupts`
// preference ("approvals") only a project blocked on a pending approval, or
// an agent plan awaiting approval, raises a banner; `prefs interrupts all` restores every attention entry.
// Read on every decision so a pref change applies without a restart.
func prefInterruptGate(p project.Project) bool {
	prefs, _ := support.LoadPreferences()
	return support.InterruptsAll(prefs.Interrupts) || reasonMayInterrupt(rules.AttentionReason(p))
}

// sendDeployFailures banners each newly claimed failed deploy. A send that
// errors gives its claim back (and forgets the file stat) so the next tick
// retries; a crash between claim and send still loses the alert (at-most-once,
// see deployalert.Release).
func sendDeployFailures(p *deployalert.Poller, send notifySender) {
	// The running app claims desktop deploy alerts and posts them natively.
	// Not claiming here leaves the failure for it (and for the catch-up
	// window if the app is gone by then), instead of a Script Editor banner.
	if notifyAppRunning() {
		return
	}
	for _, r := range p.Next(time.Now()) {
		serr := send(r.Project, deployFailedBody(r))
		interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "deploy_failed", notificationSurface(), serr)
		if serr != nil {
			fmt.Fprintf(os.Stderr, "commandem: deploy-failure notification failed for %s: %v (will retry)\n", r.Project, serr)
			_ = deployalert.Release(p.Channel, r)
			p.Forget()
		}
	}
}

// deployFailedBody words a failed deploy receipt. It counts only a nonzero
// deploy_command exit (a forced deploy too); see internal/deployalert.
func deployFailedBody(r deployalert.Receipt) string {
	body := "deploy failed"
	if r.Version != "" {
		body += " (" + r.Version + ")"
	}
	if r.Forced {
		body += ", forced past the readiness gate"
	}
	return body
}

// reasonMayInterrupt is the closed set of attention reasons allowed to
// interrupt under interrupts=approvals: a pending tool approval and an agent
// plan awaiting approval ("Approve run" is an approval).
func reasonMayInterrupt(r rules.Reason) bool {
	return r == rules.ReasonApprovals || r == rules.ReasonAgentPlan
}

// quietUnlessInterruptsAll wraps a banner-only sender (no project context)
// so it is skipped, with a logged reason, unless interrupts=all.
func quietUnlessInterruptsAll(send notifySender) notifySender {
	return func(project, reason string) error {
		prefs, _ := support.LoadPreferences()
		if !support.InterruptsAll(prefs.Interrupts) {
			fmt.Fprintf(os.Stderr, "commandem: notify: suppressed (interrupts=approvals) %s: %s\n", project, reason)
			return nil
		}
		return send(project, reason)
	}
}

func runNotifyWatcherGated(ctx context.Context, interval time.Duration, fetch notifyFetcher, send notifySender, gate interruptGate) int {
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
	// Attention entries left to the running app (see the skip below).
	deferred := map[string]bool{}

	// Failed deploys are one of the few things allowed to interrupt, and they
	// have no attention reason of their own. Gated (production) watchers only,
	// so the legacy ungated loop keeps its tested behavior. The first Observe
	// records history so old failures stay quiet.
	var deploys *deployalert.Poller
	if gate != nil {
		deploys = &deployalert.Poller{Channel: deployalert.ChannelDesktop}
		// Creates the cursor, or catches up a failure from while no desktop
		// consumer was running (within 24h, once).
		sendDeployFailures(deploys, send)
	}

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
			if deploys != nil {
				sendDeployFailures(deploys, send)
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
				if gate != nil && !gate(curProjects[name]) {
					fmt.Fprintf(os.Stderr, "commandem: notify: suppressed %s (interrupts=approvals; only a pending approval interrupts)\n", name)
					continue
				}
				if gate != nil && notifyAppRunning() {
					// Production only. The app's stream posts approvals and
					// plans natively; an osascript banner would duplicate it
					// and open Script Editor on click.
					fmt.Fprintf(os.Stderr, "commandem: notify: app is running and posts %s natively; no banner from here\n", name)
					// Not delivered by us: remember it, so if the app quits
					// while the project still needs you we banner it then.
					deferred[name] = true
					continue
				}
				reason := notifyReason(curProjects, name)
				serr := send(name, reason)
				interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "attention", notificationSurface(), serr)
				if serr != nil {
					fmt.Fprintf(os.Stderr, "commandem: notification failed for %s: %v\n", name, serr)
				}
			}

			// Running-to-closed transition: an entry the app was trusted to
			// announce is still waiting on you and nothing is left to show
			// it. Banner it once. (If the app did show it before quitting,
			// this repeats a still-unanswered item once; that is the cost of
			// not losing it when the app stream was not connected.)
			if gate != nil && len(deferred) > 0 && !notifyAppRunning() {
				for name := range deferred {
					delete(deferred, name)
					if _, still := cur[name]; !still {
						continue
					}
					serr := send(name, notifyReason(curProjects, name))
					interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), "attention", notificationSurface(), serr)
					if serr != nil {
						fmt.Fprintf(os.Stderr, "commandem: notification failed for %s: %v\n", name, serr)
					}
				}
			}
			for name := range deferred {
				if _, still := cur[name]; !still {
					delete(deferred, name) // resolved while the app was running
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
