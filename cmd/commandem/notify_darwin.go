//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"strings"
)

// notificationSurface names this platform's interactionevents notification
// surface for RecordGoNotification.
func notificationSurface() string { return "osascript" }

// sendNotification fires a macOS notification via osascript. The same
// mechanism the menubar uses (CommandemStream.swift notifyAttention).
func sendNotification(projectName, reason string) error {
	body := projectName + ": " + reason
	escaped := escapeAppleScript(body)
	script := fmt.Sprintf(`display notification "%s" with title "Commandem"`, escaped)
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
