//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// notificationSurface names this platform's interactionevents notification
// surface for RecordGoNotification.
func notificationSurface() string { return "notify_send" }

// sendNotification fires a desktop notification via notify-send (the
// freedesktop.org standard, provided by libnotify on most Linux desktops). If
// notify-send is absent (a headless node, or libnotify not installed) it
// degrades to a stderr note rather than an error, so the watcher keeps running
// -- the same "never fail the loop" contract the macOS path has.
func sendNotification(projectName, reason string) error {
	if _, err := exec.LookPath("notify-send"); err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: notify-send not found; skipping notification for %s (%s)\n",
			projectName, reason)
		return nil
	}
	spec, _ := desktopNotificationCommandFor("linux", projectName, reason)
	cmd := exec.Command(spec.program, spec.args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}
