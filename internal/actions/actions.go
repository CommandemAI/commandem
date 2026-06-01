// Package actions holds polaris's dispatch primitives - the "how to
// open a project" mechanics, extracted from cmd/polaris/main.go once
// the verb surface grew past open/log (run, stop, ask, approve all
// shipped). main.go owns arg parsing + orchestration; this package
// owns the subprocess mechanics. Each Open* returns a process exit
// code and writes its own user-facing stderr/stdout, matching the
// CLI's example-account convention.
package actions

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/example-org/private-repo/internal/claudebin"
)

// OpenClaude spawns a Terminal tab running `claude` in workingDir,
// or activates an existing tab if one is already open for this
// project (matched by custom title "polaris: <name>"). osascript
// is the reliable cross-shell way to start an interactive command
// in a new Terminal; it requires the one-time Terminal automation
// permission.
func OpenClaude(workingDir, name string) int {
	if polarisAppRunning() {
		if err := exec.Command("open", "polaris://open/"+name).Run(); err == nil {
			fmt.Printf("polaris: opened %s in Polaris.app.\n", name)
			return 0
		}
	}
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	tag := "polaris: " + name
	shellCmd := fmt.Sprintf("cd %s && exec claude", shellQuote(workingDir))
	script := fmt.Sprintf(`tell application "Terminal"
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
end tell`, escapeForAppleScript(tag), escapeForAppleScript(shellCmd), escapeForAppleScript(tag))
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: failed to open claude in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("polaris: opened claude in %s (%s).\n", name, workingDir)
	return 0
}

// ClaudeAuthLogin opens a Terminal running `claude auth login` so the
// interactive sign-in (browser / prompts) can complete in a real TTY.
// Reuses an existing "polaris: auth" tab if one is already open.
func ClaudeAuthLogin() int {
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	tag := "polaris: auth"
	script := fmt.Sprintf(`tell application "Terminal"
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
end tell`, escapeForAppleScript(tag), escapeForAppleScript("exec claude auth login"), escapeForAppleScript(tag))
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: failed to open `claude auth login`.\nstderr: %s\n",
			strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Println("polaris: opened `claude auth login` in Terminal - complete sign-in there.")
	return 0
}

// OpenCode opens workingDir in VS Code via the `code` CLI.
func OpenCode(workingDir, name string) int {
	if _, err := exec.LookPath("code"); err != nil {
		fmt.Fprintln(os.Stderr,
			"polaris: `code` CLI not on PATH. In VS Code, run the command "+
				`'Shell Command: Install "code" command in PATH'.`)
		return 1
	}
	cmd := exec.Command("code", workingDir)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "polaris: failed to open VS Code: %v\n", err)
		return 1
	}
	_ = cmd.Process.Release() // detach; we don't wait for VS Code
	fmt.Printf("polaris: opened VS Code in %s (%s).\n", name, workingDir)
	return 0
}

// OpenTerminal opens a Terminal window at workingDir.
func OpenTerminal(workingDir, name string) int {
	out, err := exec.Command("open", "-a", "Terminal", workingDir).CombinedOutput()
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"polaris: failed to open Terminal in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("polaris: opened Terminal in %s (%s).\n", name, workingDir)
	return 0
}

// polarisAppRunning returns true if Polaris.app is currently running.
func polarisAppRunning() bool {
	out, err := exec.Command("pgrep", "-f", "Polaris.app/Contents/MacOS/Polaris").Output()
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
