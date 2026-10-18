//go:build darwin

package main

import (
	"os/exec"
)

// notificationSurface names this platform's interactionevents notification
// surface for RecordGoNotification.
func notificationSurface() string { return "osascript" }

// sendNotification fires a macOS notification via osascript. The same
// mechanism the menubar uses (CommandemStream.swift notifyAttention).
func sendNotification(projectName, reason string) error {
	spec, _ := desktopNotificationCommandFor("darwin", projectName, reason)
	cmd := exec.Command(spec.program, spec.args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Run()
}
