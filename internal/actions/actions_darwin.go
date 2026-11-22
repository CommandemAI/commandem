//go:build darwin

package actions

import (
	"fmt"
	"os/exec"
	"strings"
)

// This file holds the macOS-specific dispatch mechanics: driving Terminal.app
// via osascript / AppleScript, `open` for URLs / apps / bundle ids, and the
// Commandem.app running check. The Linux equivalents live in actions_linux.go
// behind the same seam functions, so actions.go stays OS-agnostic.

// openInTerminalTab reuses an existing Terminal.app tab titled `tag` (or opens
// a new one running `shellCmd` and titles it) via osascript. Returns the
// osascript combined output + error.
func openInTerminalTab(tag, shellCmd string) ([]byte, error) {
	script := terminalScript(tag, shellCmd)
	return runCombined("osascript", "-e", script)
}

// openAppURL opens a commandem:// URL through the macOS `open` handler so
// Commandem.app receives it.
func openAppURL(url string) error {
	return exec.Command("open", url).Run()
}

// openTerminalApp opens a Terminal.app window at workingDir.
func openTerminalApp(workingDir string) ([]byte, error) {
	return runCombined("open", "-a", "Terminal", workingDir)
}

// openPathemApp opens workingDir in the Pathem file manager by bundle id.
func openPathemApp(workingDir string) ([]byte, error) {
	return runCombined("open", "-b", "com.scarcrux.pathem", workingDir)
}

// appRunning reports whether Commandem.app is currently running.
func appRunning() bool {
	out, err := exec.Command("pgrep", "-f", "Commandem.app/Contents/MacOS/Commandem").Output()
	return err == nil && len(out) > 0
}

// terminalScript builds the AppleScript that reuses an existing Terminal
// tab titled `tag` or, failing that, opens a new tab running `doCmd` and
// titles it. Both `tag` and `doCmd` are escaped for the AppleScript
// double-quoted literal, so a project name or path containing `"` / `\`
// can't break out of the string (the injection surface). Shared by
// openInTerminalTab's callers (was duplicated).
//
// The tab scan is wrapped per window in `try`: Terminal lists windows that
// have no tabs (Settings, Inspector), and `tabs of w` on one raises -1728
// ("Can't get every tab of item N of every window"), which aborted the whole
// script before the new tab opened. A window that can't be scanned is
// skipped; reuse still works for every normal window.
func terminalScript(tag, doCmd string) string {
	t := escapeForAppleScript(tag)
	c := escapeForAppleScript(doCmd)
	return fmt.Sprintf(`tell application "Terminal"
    set found to false
    repeat with w in windows
        try
            repeat with t in tabs of w
                if custom title of t is "%s" then
                    set selected tab of w to t
                    set index of w to 1
                    set found to true
                    exit repeat
                end if
            end repeat
        end try
        if found then exit repeat
    end repeat
    activate
    if not found then
        do script "%s"
        set custom title of selected tab of front window to "%s"
        set title displays custom title of selected tab of front window to true
    end if
end tell`, t, c, t)
}

// escapeForAppleScript escapes a string for an AppleScript double-
// quoted literal (backslash and double-quote only).
func escapeForAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
