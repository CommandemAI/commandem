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

// OpenClaude spawns a Terminal window running `claude` in workingDir.
// osascript is the reliable cross-shell way to start an interactive
// command in a new Terminal; it requires the one-time Terminal
// automation permission.
func OpenClaude(workingDir, name string) int {
	// Guard only: the actual `claude` runs in Terminal.app under the
	// login shell (which resolves it fine); this just avoids opening
	// a Terminal when claude genuinely isn't installed. Resolver, not
	// bare LookPath, so a GUI-minimal PATH doesn't false-negative.
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	shellCmd := fmt.Sprintf("cd %s && claude", shellQuote(workingDir))
	script := fmt.Sprintf(`tell application "Terminal"
    activate
    do script "%s"
end tell`, escapeForAppleScript(shellCmd))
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
// polaris NEVER handles the token - claude owns its own auth; this is
// just dispatch, like OpenClaude.
func ClaudeAuthLogin() int {
	// Guard only: the actual `claude` runs in Terminal.app under the
	// login shell (which resolves it fine); this just avoids opening
	// a Terminal when claude genuinely isn't installed. Resolver, not
	// bare LookPath, so a GUI-minimal PATH doesn't false-negative.
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "polaris: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	script := fmt.Sprintf(`tell application "Terminal"
    activate
    do script "%s"
end tell`, escapeForAppleScript("claude auth login"))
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
