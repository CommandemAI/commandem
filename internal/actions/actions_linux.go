//go:build linux

package actions

import (
	"fmt"
	"os"
	"os/exec"
)

// This file holds the Linux equivalents of the macOS dispatch mechanics in
// actions_darwin.go, behind the same seam functions so actions.go stays
// OS-agnostic. Linux has no single AppleScript-equivalent for reusing a titled
// terminal TAB across desktop environments, so terminal launches are
// best-effort: a NEW terminal window running the command via the first
// available terminal emulator. URL opens go through xdg-open. Pathem is a
// macOS-only app, so it degrades to a clean "unsupported" message.

// linuxTerminals is the ordered fallback list of terminal-emulator binaries
// tried when $TERMINAL is unset. x-terminal-emulator is the Debian alternatives
// symlink; the rest cover the common desktops.
var linuxTerminals = []string{
	"x-terminal-emulator",
	"gnome-terminal",
	"konsole",
	"xfce4-terminal",
	"alacritty",
	"kitty",
	"foot",
	"xterm",
}

// terminalLauncher resolves the terminal emulator to use and builds the argv
// that runs `shellCmd` (a `cd <dir> && exec <agent>` one-liner) inside it. It
// returns the binary name, the full argv, and whether a terminal was found.
// Split out as a package var so the Linux dispatch tests can assert the argv
// without spawning a real terminal.
var terminalLauncher = func(shellCmd string) (bin string, argv []string, found bool) {
	// $TERMINAL is the user's explicit choice; honor it first.
	if t := os.Getenv("TERMINAL"); t != "" {
		if _, err := exec.LookPath(t); err == nil {
			return t, terminalArgv(t, shellCmd), true
		}
	}
	for _, t := range linuxTerminals {
		if _, err := exec.LookPath(t); err == nil {
			return t, terminalArgv(t, shellCmd), true
		}
	}
	return "", nil, false
}

// terminalArgv builds the "run this command in the terminal" argv for a given
// emulator. Most emulators accept `-e <cmd...>`; a couple want a distinct form.
// The command is run through `sh -c` so the `cd <dir> && exec <agent>`
// one-liner (already shell-quoted by LaunchLine) is interpreted correctly.
func terminalArgv(bin, shellCmd string) []string {
	inner := []string{"sh", "-c", shellCmd}
	switch bin {
	case "gnome-terminal":
		// gnome-terminal uses `--` to separate its flags from the command.
		return append([]string{"--"}, inner...)
	default:
		// x-terminal-emulator / konsole / xterm / alacritty / kitty / foot /
		// xfce4-terminal all accept `-e <cmd...>`.
		return append([]string{"-e"}, inner...)
	}
}

// openInTerminalTab launches `shellCmd` in a NEW terminal window (Linux has no
// portable titled-tab reuse). Returns combined output + error; when no terminal
// emulator is found it returns a helpful error naming the working command so the
// user can run it by hand.
func openInTerminalTab(_, shellCmd string) ([]byte, error) {
	bin, argv, found := terminalLauncher(shellCmd)
	if !found {
		return nil, fmt.Errorf(
			"no terminal emulator found (tried $TERMINAL and %v). Run this yourself:\n  %s",
			linuxTerminals, shellCmd)
	}
	cmd := exec.Command(bin, argv...)
	// Detach: we don't wait for an interactive terminal to exit.
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	_ = cmd.Process.Release()
	return nil, nil
}

// openAppURL opens a URL via xdg-open. On a headless node with no commandem GUI
// there is nothing to receive a commandem:// URL, so a failure here just falls
// through to the terminal path in the caller (OpenClaude).
func openAppURL(url string) error {
	if _, err := exec.LookPath("xdg-open"); err != nil {
		return err
	}
	return exec.Command("xdg-open", url).Run()
}

// openTerminalApp opens a terminal window at workingDir via the same
// best-effort emulator resolution, starting an interactive shell there.
func openTerminalApp(workingDir string) ([]byte, error) {
	// `cd <dir> && exec $SHELL -i` lands an interactive shell in the dir.
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	line := fmt.Sprintf("cd %s && exec %s", shellQuote(workingDir), shell)
	return openInTerminalTab("commandem: terminal", line)
}

// openPathemApp: Pathem is a macOS-only file manager. On Linux report it
// cleanly as unsupported (never panic) so the caller prints a graceful message.
func openPathemApp(workingDir string) ([]byte, error) {
	return []byte("Pathem is macOS-only; open the directory in your file manager:\n  " + workingDir),
		fmt.Errorf("unsupported on this OS")
}

// appRunning: there is no Commandem.app on Linux, so the in-app routing path is
// never taken; OpenClaude falls through to the terminal launch.
func appRunning() bool { return false }
