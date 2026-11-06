package main

import (
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/CommandemAI/commandem/internal/interactionevents"
	"github.com/CommandemAI/commandem/internal/outbox"
	"github.com/CommandemAI/commandem/internal/support"
)

// Notification routing (owner decision 2026-11-04, internal/outbox).
//
// Direct osascript banners are attributed to Script Editor, so a click opens
// a broken Script Editor document and the app's quiet-by-default policy is
// bypassed. On macOS these paths now append a Note to the outbox and let the
// app post natively. Only a MUST-DELIVER kind (sign-in expired, deployment
// cap) still falls back to osascript, and only while the app is not running.
//
// What routes where (every Go path that used osascript / sendNotification):
//
//	outbox, app posts      sign-in expired (alert), deployment cap (alert),
//	                       CLI health, Claude version, directives changed,
//	                       new screenshot (quiet)
//	app-owned              attention (approvals, plans): the app's own stream
//	                       posts these, so `notify` stays silent while the app
//	                       runs and uses osascript only when it is closed
//	app-owned (claim)      failed deploys: the app claims them through
//	                       internal/deployalert, so `notify` does not claim
//	                       while the app runs (the failure stays unclaimed
//	                       for the app) and banners via osascript when closed
//	unchanged (osascript)  owned agent reminders (already quiet unless
//	                       interrupts=all) and the `triggers` notify action
//	                       (a declared exception under a user-started watch)

// Seams. Production values; tests replace them.
var (
	// Platform seam exercises the real non-macOS branch with an owned sender.
	routeNoteOS = runtime.GOOS
	// notifyAppRunning is the real signal: a kernel flock the app holds.
	notifyAppRunning = func() bool { return outbox.AppRunning(support.Dir()) }
	// osascriptSend is the fallback banner.
	osascriptSend notifySender = sendNotification
	// outboxPath resolves lazily so tests can set COMMANDEM_HOME per case.
	outboxPath = outbox.Path
	// outboxNow is the clock.
	outboxNow = time.Now
)

// journalSource maps an outbox kind to its interactionevents source name for
// the osascript fallback (the app records its own stages for native posts).
var journalSource = map[string]string{
	outbox.KindSignIn:        "auth",
	outbox.KindDeploymentCap: "system",
	outbox.KindCLIHealth:     "cli-health",
	outbox.KindClaudeVersion: "claude-version",
	outbox.KindDirectiveSync: "directive_sync",
	outbox.KindScreenshot:    "screenshot",
}

// outboxSender returns a notifySender that routes (title, body) as kind.
// destination is the app route a click opens ("" = just activate the app).
func outboxSender(kind, destination string) notifySender {
	return func(title, body string) error {
		return routeNote(kind, title, body, destination)
	}
}

func routeNote(kind, title, body, destination string) error {
	if routeNoteOS != "darwin" {
		// Non-macOS has no app outbox consumer. Preserve must-deliver alerts,
		// but quiet kinds still need the owner interruption opt-in.
		pol := outbox.PolicyFor(kind)
		if !pol.MustDeliver {
			prefs, _ := support.LoadPreferences()
			if !support.InterruptsAll(prefs.Interrupts) {
				fmt.Fprintf(os.Stderr, "commandem: notification suppressed (%s): interrupts=approvals\n", kind)
				return nil
			}
		}
		return fallbackBanner(kind, title, body)
	}
	pol := outbox.PolicyFor(kind)
	n := outbox.New(kind, title, body, destination, "", outboxNow())
	path := outboxPath()
	if err := outbox.Append(path, n); err != nil {
		if outbox.WasStored(err) {
			fmt.Fprintf(os.Stderr, "commandem: notification outbox retention warning (%s): %v\n", kind, err)
			// The app may read this record; preserve the normal shared claim path.
		} else {
			fmt.Fprintf(os.Stderr, "commandem: notification outbox append failed (%s): %v\n", kind, err)
			if pol.MustDeliver && !notifyAppRunning() {
				return fallbackBanner(kind, title, body)
			}
			return err
		}
	}
	if !pol.MustDeliver || notifyAppRunning() {
		return nil // the app delivers it (or it waits for the app)
	}
	// App not running and this kind must not be lost. Claim under the file
	// lock first: if the app started and already claimed it, we do nothing,
	// so it is never posted twice.
	won, err := outbox.Claim(path, n.ID, "osascript", outboxNow())
	if err != nil || !won {
		return err
	}
	return fallbackBanner(kind, title, body)
}

func fallbackBanner(kind, title, body string) error {
	err := osascriptSend(title, body)
	if src := journalSource[kind]; src != "" {
		interactionevents.RecordGoNotification(interactionevents.DefaultJournal(), src, notificationSurface(), err)
	}
	return err
}
