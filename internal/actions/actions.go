// Package actions holds commandem's dispatch primitives - the "how to
// open a project" mechanics, extracted from cmd/commandem/main.go once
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
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/codexbin"
	"github.com/CommandemAI/commandem/internal/geminibin"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/musebin"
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

// inTmux reports whether commandem was invoked from inside a tmux session.
func inTmux() bool { return os.Getenv("TMUX") != "" }

// OpenAppURL opens a commandem:// deep link through the OS handler (launching
// Commandem.app if it isn't already running). Exported for the open verb's
// Mission-ref path (`commandem open '<project>@m-id'`; #N remains accepted).
func OpenAppURL(url string) error { return openAppURL(url) }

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
	if appRunning() {
		if err := OpenAppURL("commandem://open/" + name); err == nil {
			fmt.Printf("commandem: opened %s in Commandem.app.\n", name)
			return 0
		}
	}
	tag := "commandem: " + name
	shellCmd := LaunchLine(workingDir, "claude")
	out, err := openInTerminalTab(tag, shellCmd)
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
	out, err := openInTerminalTab(tag, shellCmd)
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
	out, err := openInTerminalTab(tag, "exec claude auth login")
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open `claude auth login`.\nstderr: %s\n",
			strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Println("commandem: opened `claude auth login` in Terminal - complete sign-in there.")
	return 0
}

// codePath resolves the `code` CLI without trusting the inherited PATH.
//
// Why this exists (the claudebin lesson, second occurrence): the menubar is a
// GUI process, so it inherits launchd's PATH (/usr/bin:/bin:/usr/sbin:/sbin)
// and NOT the user's shell PATH. `code` installs to /usr/local/bin (or
// /opt/homebrew/bin), neither of which is on that PATH -- so a bare
// exec.LookPath("code") succeeds in a terminal and fails from the tray menu,
// which is exactly the field report ("open project in VS Code from the tray
// did nothing"). Candidates are tried in order, then LookPath as the terminal
// path, then VS Code's own bundled CLI, which needs no PATH at all.
func codePath() string {
	if p, err := exec.LookPath("code"); err == nil {
		return p
	}
	cands := []string{
		"/opt/homebrew/bin/code",
		"/usr/local/bin/code",
		"/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code",
	}
	if home, err := os.UserHomeDir(); err == nil {
		cands = append(cands,
			filepath.Join(home, ".local", "bin", "code"),
			filepath.Join(home, "Applications", "Visual Studio Code.app",
				"Contents", "Resources", "app", "bin", "code"))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}
	return ""
}

// OpenCode opens workingDir in VS Code via the `code` CLI.
func OpenCode(workingDir, name string) int {
	bin := codePath()
	if bin == "" {
		fmt.Fprintln(os.Stderr,
			"commandem: `code` CLI not found. In VS Code, run the command "+
				`'Shell Command: Install "code" command in PATH'.`)
		return 1
	}
	cmd := exec.Command(bin, workingDir)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: failed to open VS Code: %v\n", err)
		return 1
	}
	_ = cmd.Process.Release() // detach; we don't wait for VS Code
	fmt.Printf("commandem: opened VS Code in %s (%s).\n", name, workingDir)
	return 0
}

// OpenCloud dispatches a NEW Claude Code cloud session for workingDir via
// `claude --cloud "<task>"`. Anthropic's own CLI refuses to CREATE a cloud
// session outside a real interactive terminal -- verified 2026-09-23:
// `claude -p --cloud "<task>" --output-format json` errors "--cloud cannot
// be combined with --print" and a piped/redirected bare `claude --cloud
// "<task>"` errors "--cloud requires an interactive terminal". The
// --output-format json shape the docs show is for MESSAGING an existing
// session (-p "msg" --cloud <session-id>), not for creating one. So this
// launches a real Terminal tab like OpenClaude/OpenAgent rather than
// shelling the subprocess directly and parsing its output. The cloud
// session keeps running on Anthropic's infrastructure independent of that
// tab -- watch it there, at claude.ai/code, or pull it back locally with
// `open --teleport`.
func OpenCloud(workingDir, name, task string) int {
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	bareCmd, err := cloudLaunchCommand(task)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: failed to stage the cloud task: %v\n", err)
		return 1
	}
	if inTmux() {
		return openInTmux(workingDir, name+" (cloud)", bareCmd)
	}
	tag := "commandem: " + name + " (cloud)"
	shellCmd := LaunchLine(workingDir, bareCmd)
	out, err := openInTerminalTab(tag, shellCmd)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open a cloud session for %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened a cloud session for %s in Terminal (%s).\n"+
		"commandem: watch that window for the session ID + URL once it provisions, or check claude.ai/code.\n"+
		"commandem: needs a GitHub remote on the repo and the Claude GitHub App (or `/web-setup`) with access to it.\n",
		name, workingDir)
	return 0
}

// cloudLaunchCommand builds the shell command that dispatches a cloud
// session for a (possibly long) task description. AppleScript's `do script`
// has an undocumented practical LENGTH limit for its literal argument --
// verified 2026-09-23: a real ~1.4KB task hung with no `claude` process ever
// spawned, and a quote-free 1289-char filler string reproduced the identical
// hang, ruling out a quoting bug. So the task is staged to a temp file and
// read back by the INNER shell at execution time (never embedded in the
// AppleScript literal itself, which stays short regardless of task length);
// the inner shell reads then deletes the file before exec'ing claude, so
// nothing lingers on disk even though this process's Go code returns long
// before the spawned Terminal tab actually runs the command.
func cloudLaunchCommand(task string) (string, error) {
	tmp, err := os.CreateTemp("", "commandem-cloud-task-*.txt")
	if err != nil {
		return "", err
	}
	defer tmp.Close()
	if _, err := tmp.WriteString(task); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	inner := fmt.Sprintf(`T=$(cat %s); rm -f %s; exec claude --cloud "$T"`,
		shellQuote(tmp.Name()), shellQuote(tmp.Name()))
	return "sh -c " + shellQuote(inner), nil
}

// OpenTeleport pulls a cloud session into a local terminal via `claude
// --teleport`, opening the interactive session picker. Like OpenCloud,
// --teleport needs a real terminal.
func OpenTeleport(workingDir, name string) int {
	if claudebin.Path() == "" {
		fmt.Fprintln(os.Stderr, "commandem: "+claudebin.NotFoundMsg+". Install Claude Code first.")
		return 1
	}
	bareCmd := "claude --teleport"
	if inTmux() {
		return openInTmux(workingDir, name+" (teleport)", bareCmd)
	}
	tag := "commandem: " + name + " (teleport)"
	shellCmd := LaunchLine(workingDir, bareCmd)
	out, err := openInTerminalTab(tag, shellCmd)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open teleport for %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened teleport for %s in Terminal (%s).\n", name, workingDir)
	return 0
}

// OpenTerminal opens a Terminal window at workingDir.
func OpenTerminal(workingDir, name string) int {
	out, err := openTerminalApp(workingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open Terminal in %s.\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened Terminal in %s (%s).\n", name, workingDir)
	return 0
}

// OpenPathem opens workingDir in the Pathem file manager. On macOS it launches
// by bundle id (`open -b`), so it resolves Pathem wherever it lives and fails
// with a clear message when Pathem isn't installed - the menubar already hides
// the item in that case, but a CLI user gets the hint. On Linux there is no
// Pathem, so it degrades to a clean "unsupported" message.
func OpenPathem(workingDir, name string) int {
	out, err := openPathemApp(workingDir)
	if err != nil {
		fmt.Fprintf(os.Stderr,
			"commandem: failed to open Pathem in %s (is Pathem installed?).\nstderr: %s\n",
			name, strings.TrimSpace(string(out)))
		return 1
	}
	fmt.Printf("commandem: opened Pathem in %s (%s).\n", name, workingDir)
	return 0
}

// shellQuote wraps s in POSIX single quotes, escaping embedded single
// quotes by closing, backslash-escaping, and reopening.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// OpenAntigravitySignIn remains a compatibility entry point.
func OpenAntigravitySignIn() int { return OpenProviderSignIn("antigravity") }

// SignInOptions selects a variant of a provider's native sign-in flow.
// Console asks Claude Code for its Anthropic Console (API-credit billing)
// login, `claude auth login --console`; no other provider has that flow.
type SignInOptions struct {
	Console bool
}

// ProviderSignInCommand chooses only verified, interactive native login flows.
func providerSignInExecutable(provider string, opts SignInOptions) (string, []string, error) {
	if opts.Console && provider != "claude" {
		return "", nil, fmt.Errorf("--console sign-in is only available for claude, not %s", provider)
	}
	var bin string
	var args []string
	switch provider {
	case "antigravity":
		bin = antigravitybin.Path()
	case "codex":
		bin = codexbin.Path()
		args = []string{"login"}
	case "claude":
		bin = claudebin.Path()
		args = []string{"auth", "login"}
		if opts.Console {
			args = append(args, "--console")
		}
	case "gemini":
		bin = geminibin.Path()
	case "grok":
		// EXPERIMENTAL (Mission m-0dbd288f, grok-signin follow-up): the native
		// `grok login` flow itself, independent of the still-qualification-
		// pending `commandem account --agent grok login/status`. Grok's own
		// docs (the grok build local qualification design note (internal);
		// ~/.grok/docs/user-guide/02-authentication.md) name `login` as the
		// re-authenticate entry point -- same shape as codex's single-arg
		// `login`.
		bin = grokbin.Path()
		args = []string{"login"}
	case "muse":
		// EXPERIMENTAL: `muse login` approves a code in the browser (verified
		// against the installed 1.4.15 --help). Muse has no named-profile
		// root Commandem supports, so there is no profile home to isolate.
		bin = musebin.Path()
		args = []string{"login"}
	case "copilot", "opencode", "cursor", "goose":
		// Mission 1138: the vendor's own sign-in, opened in Terminal and nothing
		// more. These CLIs have no Commandem-owned profile root, so nothing is
		// isolated; resolution is a plain PATH lookup, never a guessed path.
		name, a := acpSignInRecipe(provider)
		bin, args = lookPathOrEmpty(name), a
	default:
		return "", nil, fmt.Errorf("sign-in is unavailable for %s", provider)
	}
	if bin == "" {
		return "", nil, fmt.Errorf("%s CLI not found; install it before signing in", provider)
	}
	return bin, args, nil
}

// RunProviderSignIn replaces this CLI process inside the caller-owned PTY.
// The terminal retains ownership; closing it cannot orphan a wrapper process.
func RunProviderSignIn(provider string) int {
	return RunProviderSignInAt(provider, "")
}

func RunProviderSignInAt(provider, profileHome string) int {
	return RunProviderSignInWith(provider, profileHome, SignInOptions{})
}

func RunProviderSignInWith(provider, profileHome string, opts SignInOptions) int {
	bin, args, err := providerSignInExecutable(provider, opts)
	if err == nil {
		env := os.Environ()
		switch provider {
		case "claude":
			env = claudebin.CleanEnvAt(profileHome)
		case "codex":
			env = codexbin.EnvAt(bin, profileHome)
		case "gemini":
			env = geminibin.EnvAt(bin, profileHome)
		case "antigravity":
			env = antigravitybin.EnvAt(bin, profileHome)
		case "grok":
			// Grok has no inherited default root (unlike claude/codex/gemini,
			// whose EnvAt always resolves). Without an explicit account/
			// GROK_HOME, this leaves env as the inherited os.Environ() above,
			// so grok uses its own native ~/.grok state untouched -- the same
			// "no silent override" contract RuntimeHome already encodes for
			// an unselected default (docs/design-grok-state-profile-
			// preparation.md). A given profileHome still isolates the run.
			if profileHome != "" {
				if isolated, envErr := grokbin.EnvAt(bin, profileHome); envErr == nil {
					env = isolated
				} else {
					fmt.Fprintf(os.Stderr, "Could not start grok sign-in: %v\n", envErr)
					return 1
				}
			}
		}
		err = execProviderSignIn(bin, args, env)
	}
	fmt.Fprintf(os.Stderr, "Could not start %s sign-in: %v\n", provider, err)
	return 1
}

func ProviderSignInCommand(provider string) (string, error) {
	return ProviderSignInCommandAt(provider, "")
}

func ProviderSignInCommandAt(provider, profileHome string) (string, error) {
	return ProviderSignInCommandWith(provider, profileHome, SignInOptions{})
}

func ProviderSignInCommandWith(provider, profileHome string, opts SignInOptions) (string, error) {
	bin, args, err := providerSignInExecutable(provider, opts)
	if err != nil {
		return "", err
	}
	parts := []string{}
	// Preserve only the provider profile directory, never credentials. The
	// Terminal shell may otherwise sign into a different profile than the app.
	profileKey := ""
	if provider == "codex" {
		profileKey = "CODEX_HOME"
	}
	if provider == "claude" {
		profileKey = "CLAUDE_CONFIG_DIR"
	}
	if provider == "gemini" {
		profileKey = "GEMINI_CLI_HOME"
	}
	if provider == "grok" {
		profileKey = "GROK_HOME"
	}
	if provider == "antigravity" && profileHome != "" {
		// HOME is replaced only for a named profile; the default launches
		// exactly as before, with no `env HOME=` prefix.
		profileKey = "HOME"
	}
	profileValue := os.Getenv(profileKey)
	if profileHome != "" {
		profileValue = profileHome
	}
	if profileKey != "" && profileValue != "" {
		parts = append(parts, "env", shellQuote(profileKey+"="+profileValue))
	}
	parts = append(parts, shellQuote(bin))
	for _, arg := range args {
		parts = append(parts, shellQuote(arg))
	}
	return strings.Join(parts, " "), nil
}

// OpenProviderSignIn leaves OAuth/code entry entirely in the native CLI.
func OpenProviderSignIn(provider string) int {
	return OpenProviderSignInAt(provider, "")
}

func OpenProviderSignInAt(provider, profileHome string) int {
	return OpenProviderSignInWith(provider, profileHome, SignInOptions{})
}

func OpenProviderSignInWith(provider, profileHome string, opts SignInOptions) int {
	command, err := ProviderSignInCommandWith(provider, profileHome, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	tag := fmt.Sprintf("%s sign-in %d", provider, time.Now().UnixNano())
	out, err := openInTerminalTab(tag, "cd "+shellQuote(home)+" && "+command)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Could not open sign-in: %v: %s\n", err, out)
		return 1
	}
	fmt.Println("Complete sign-in in Terminal and your browser. Follow the native instructions for any code, then return to Commandem to check the connection.")
	return 0
}

// acpSignInRecipe is the executable and argv that open each agent's own
// sign-in. Copilot's is from its --help (copilot 1.0.109); OpenCode's and
// Cursor's are from vendor documentation (neither is installed on the build
// machine), and goose's is its multi-provider configure wizard.
func acpSignInRecipe(provider string) (string, []string) {
	switch provider {
	case "copilot":
		return "copilot", []string{"login"}
	case "opencode":
		return "opencode", []string{"auth", "login"}
	case "cursor":
		return "cursor-agent", []string{"login"}
	}
	return "goose", []string{"configure"}
}

func lookPathOrEmpty(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}
