// Package actions holds commandem's dispatch primitives - the "how to
// open a project" mechanics, extracted from cmd/commandem/main.go once
// the verb surface grew past open/log (run, stop, ask, approve all
// shipped). main.go owns arg parsing + orchestration; this package
// owns the subprocess mechanics. Each Open* returns a process exit
// code and writes its own user-facing stderr/stdout, matching the
// CLI's error-at-the-boundary convention.
package actions

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/Scarcrux/commandem/internal/agentcli"
	"github.com/Scarcrux/commandem/internal/claudebin"
)

// runCombined is the seam through which dispatch primitives spawn a
// command and capture its combined output. A package var (not a direct
// exec call) so tests can capture the argv and stub the result without
// actually spawning osascript / open -- the dispatch mechanics are then
// unit-testable (argv + exit-code logic), mirroring the Swift side's
// PolarisDispatchArgsTests.
var runCombined = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// terminalScript builds the AppleScript that reuses an existing Terminal
// tab titled `tag` or, failing that, opens a new tab running `doCmd` and
// titles it. Both `tag` and `doCmd` are escaped for the AppleScript
// double-quoted literal, so a project name or path containing `"` / `\`
// can't break out of the string (the injection surface). Shared by
// OpenClaude and ClaudeAuthLogin (was duplicated).
func terminalScript(tag, doCmd string) string {
	t := escapeForAppleScript(tag)
	c := escapeForAppleScript(doCmd)
	return fmt.Sprintf(`tell application "Terminal"
    set found to false
    repeat with w in windows
        repeat with t in tabs of w
            if custom title of t is "%s" then
                set selected tab of w to t
                set index of w to 1
                set found to true
                exit repeat
            end if
        end repeat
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

// inTmux reports whether commandem was invoked from inside a tmux session.
func inTmux() bool { return os.Getenv("TMUX") != "" }

// openInTmux opens `bareCmd` in a NEW tmux window (start dir workingDir, named
// for the project) in the CURRENT session. This is the fix for a tmux-native
// dev: `commandem open` from inside tmux lands where they actually work instead
// of a foreign Terminal.app window (the audit's "the act layer doesn't live
// where I do" gap). Returns the exit code.
func openInTmux(workingDir, name, bareCmd string) int {
	win := name
	if len(win) > 24 {
		win = win[:24]
	}
	out, err := runCombined("tmux", "new-window", "-c", workingDir, "-n", win, bareCmd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: tmux new-window failed: %s\n", strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened %s in a new tmux window (%s).\n", name, workingDir)
	return 0
}

// LaunchLine is the shell one-liner that starts a coding agent in workingDir:
// `cd <dir> && exec <cmd>`. It's the payload for `open --print` (emit it for
// your own keybind / tmux binding) AND what the Terminal.app path runs, so the
// printed line and the spawned command never diverge. `bareCmd` is the agent's
// own launch command ("claude", "codex ...").
func LaunchLine(workingDir, bareCmd string) string {
	return fmt.Sprintf("cd %s && exec %s", shellQuote(workingDir), bareCmd)
}

// OpenClaude opens `claude` in workingDir. Precedence: a tmux window when
// invoked from tmux (lands in your multiplexer); else Commandem.app when it's
// running; else a Terminal.app tab (reused/activated by the "commandem: <name>"
// title). osascript is the reliable cross-shell way to start an interactive
// command in a new Terminal; it needs the one-time Terminal automation
// permission.
func OpenClaude(workingDir, name string) int {
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	if inTmux() {
		return openInTmux(workingDir, name, "claude")
	}
	if polarisAppRunning() {
		if err := exec.Command("open", "commandem://open/"+name).Run(); err == nil {
			fmt.Printf("commandem: opened %s in Commandem.app.\n", name)
			return 0
		}
	}
	tag := "commandem: " + name
	shellCmd := LaunchLine(workingDir, "claude")
	script := terminalScript(tag, shellCmd)
	out, err := runCombined("osascript", "-e", script)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open claude in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened claude in %s (%s).\n", name, workingDir)
	return 0
}

// OpenAgent dispatches workingDir to the given coding-agent CLI (P1 of the
// conductor roadmap). For claude it delegates to OpenClaude so the Commandem.app
// in-app routing is preserved; for every other agent it launches the native
// CLI in a real Terminal TTY (reusing/activating an existing "commandem: <name>"
// tab). The binary must be on PATH -- checked first, with the install hint on
// a miss, so a configured-but-uninstalled agent fails loudly instead of
// silently falling back to the wrong agent.
func OpenAgent(workingDir, name string, agent agentcli.Agent) int {
	if agent.Name == agentcli.DefaultAgent {
		return OpenClaude(workingDir, name)
	}
	if agent.Path() == "" {
		fmt.Fprintf(os.Stderr,
			"commandem: %s CLI (`%s`) not on PATH. Install: %s\n",
			agent.Label, agent.Bin, agent.Install)
		return 1
	}
	if inTmux() {
		return openInTmux(workingDir, name, agent.LaunchCommand())
	}
	tag := "commandem: " + name
	// The agent command comes from the trusted built-in registry (not user
	// input); only workingDir is shell-quoted.
	shellCmd := LaunchLine(workingDir, agent.LaunchCommand())
	script := terminalScript(tag, shellCmd)
	out, err := runCombined("osascript", "-e", script)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open %s in %s.\nstderr: %s\n",
			agent.Label, name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened %s in %s (%s).\n", agent.Label, name, workingDir)
	return 0
}

// ClaudeAuthLogin opens a Terminal running `claude auth login` so the
// interactive sign-in (browser / prompts) can complete in a real TTY.
// Reuses an existing "commandem: auth" tab if one is already open.
func ClaudeAuthLogin() int {
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	tag := "commandem: auth"
	script := terminalScript(tag, "exec claude auth login")
	out, err := runCombined("osascript", "-e", script)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open `claude auth login`.\nstderr: %s\n",
			strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Println("commandem: opened `claude auth login` in Terminal - complete sign-in there.")
	return 0
}

// OpenCode opens workingDir in VS Code via the `code` CLI.
func OpenCode(workingDir, name string) int {
	if _, err := exec.LookPath("code"); err != nil {
		fmt.Fprintln(os.Stderr,
			"commandem: `code` CLI not on PATH. In VS Code, run the command "+
				`'Shell Command: Install "code" command in PATH'.`)
		return 1
	}
	cmd := exec.Command("code", workingDir)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: failed to open VS Code: %v\n", err)
		return 1
	}
	_ = cmd.Process.Release() // detach; we don't wait for VS Code
	fmt.Printf("commandem: opened VS Code in %s (%s).\n", name, workingDir)
	return 0
}

// OpenTerminal opens a Terminal window at workingDir.
func OpenTerminal(workingDir, name string) int {
	out, err := runCombined("open", "-a", "Terminal", workingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open Terminal in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened Terminal in %s (%s).\n", name, workingDir)
	return 0
}

// OpenPathem opens workingDir in the Pathem file manager. Launched by bundle id
// (`open -b`), so it resolves Pathem wherever it lives and fails with a clear
// message when Pathem isn't installed - the menubar already hides the item in
// that case, but a CLI user gets the hint.
func OpenPathem(workingDir, name string) int {
	out, err := runCombined("open", "-b", "com.scarcrux.pathem", workingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open Pathem in %s (is Pathem installed?).\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened Pathem in %s (%s).\n", name, workingDir)
	return 0
}

// polarisAppRunning returns true if Commandem.app is currently running.
func polarisAppRunning() bool {
	out, err := exec.Command("pgrep", "-f", "Commandem.app/Contents/MacOS/Commandem").Output()
	return err == nil && len(out) > 0
}

// shellQuote wraps s in POSIX single quotes, escaping embedded single
// quotes by closing, backslash-escaping, and reopening.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// escapeForAppleScript escapes a string for an AppleScript double-
// quoted literal (backslash and double-quote only).
func escapeForAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
