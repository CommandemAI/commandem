// Package launchd manages the user-scope LaunchAgent plist that keeps
// `commandem daemon` running across logout. Replaces the manual steps in
// the v0.4.0 release notes (write plist + launchctl load) with a
// single `commandem launchd install`.
//
// Scope: user-only (~/Library/LaunchAgents); commandem is a personal
// command center and there's no reason for a system-wide daemon.
package launchd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

// defaultLabelPrefix is the reverse-DNS namespace (scarcrux.com) for every
// commandem launchd job. It is the single source the six job labels derive
// from, overridable via COMMANDEM_LABEL_PREFIX so a fork/contributor isn't
// pinned to one brand. Changing it orphans any jobs already installed under
// the old prefix -- bootout + reinstall to migrate (or set the env var to
// keep an existing namespace).
const defaultLabelPrefix = "com.scarcrux.commandem"

// legacyLabelPrefix is the pre-rename (Polaris) namespace. On install we bootout
// any job still registered under it for the SAME job id (see migrateLegacyLabel),
// so renaming the prefix doesn't leave a duplicate agent running under the old
// brand. No-op under a custom COMMANDEM_LABEL_PREFIX.
const legacyLabelPrefix = "com.scarcrux.polaris"

// LabelPrefix returns the active reverse-DNS prefix for launchd job ids:
// COMMANDEM_LABEL_PREFIX if set, else defaultLabelPrefix.
func LabelPrefix() string {
	if p := strings.TrimSpace(os.Getenv("COMMANDEM_LABEL_PREFIX")); p != "" {
		return p
	}
	return defaultLabelPrefix
}

// The six launchd job identifiers, each derived from LabelPrefix() so the
// namespace lives in exactly one place. Distinct labels (+ plist + log)
// per job so installing/uninstalling one never touches another. Computed
// once at package init (the env doesn't change within a CLI process).
var (
	// Label is the daemon job. (Matches the Bundle ID convention even
	// though commandem isn't a bundled app; launchctl doesn't care.)
	Label = LabelPrefix() + ".daemon"
	// RunnerLabel is the phase-15b agent runner.
	RunnerLabel = LabelPrefix() + ".runner"
	// NotifyLabel is the standalone notification watcher.
	NotifyLabel = LabelPrefix() + ".notify"
	// SlackLabel is the Slack webhook poster.
	SlackLabel = LabelPrefix() + ".slack"
	// ClaudeCheckLabel is the periodic claude-CLI version watcher.
	ClaudeCheckLabel = LabelPrefix() + ".claude-check"
	// LinksLabel is the periodic link-check routine.
	LinksLabel = LabelPrefix() + ".links"
)

// agentSpec parameterizes one launchd job. The daemon and the runner
// differ only in label, the program args after the binary, and
// KeepAlive: the daemon is a supervised long-lived loop (respawn on
// exit); the runner is RunAtLoad-only (KeepAlive=false) so a
// deliberate `commandem kill` is NOT silently undone by a launchd
// respawn within the session.
type agentSpec struct {
	Label     string
	Args      []string // program args after the binary path
	LogBase   string   // log filename under ~/Library/Logs
	KeepAlive bool
	// StartInterval > 0 makes this a periodic one-shot timer (launchd
	// re-spawns it every N seconds), instead of a supervised loop. Used
	// by the claude-version watcher; 0 = the existing RunAtLoad behavior.
	StartInterval int
	// ThrottleInterval is launchd's minimum seconds between respawns of a
	// KeepAlive job. Without it, a job that exits fatally at startup (e.g.
	// a corrupt state file the process can't get past) busy-loops as fast
	// as launchd can fork it, pegging a core and flooding the log. Set on
	// every KeepAlive=true job as a backstop; 0 omits the key (launchd's
	// default 10s applies, but we set it explicitly to be safe). Ignored
	// by launchd for one-shot (StartInterval) jobs.
	ThrottleInterval int
}

func daemonSpec() agentSpec {
	return agentSpec{Label: Label, Args: []string{"daemon"},
		LogBase: "commandem-daemon.log", KeepAlive: true, ThrottleInterval: 30}
}

// runnerSpec is the installed runner job. It passes --from-launchd so
// the runner HONORS a prior stop sentinel instead of clearing it (a
// non-interactive start is not the explicit per-invocation intent a
// manual `commandem runner` is). extra carries the user's chosen
// --interval/--budget-runs/--auto-execute.
func runnerSpec(extra []string) agentSpec {
	return agentSpec{Label: RunnerLabel,
		Args:    append([]string{"runner", "--from-launchd"}, extra...),
		LogBase: "commandem-runner.log", KeepAlive: false}
}

// notifySpec is the installed notification watcher job. extra carries
// the user's chosen --interval. KeepAlive=true so launchd restarts
// the watcher if it crashes (same as the daemon: it's a long-lived
// loop, unlike the runner which is one-shot-per-login).
func notifySpec(extra []string) agentSpec {
	return agentSpec{Label: NotifyLabel,
		Args:    append([]string{"notify"}, extra...),
		LogBase: "commandem-notify.log", KeepAlive: true, ThrottleInterval: 30}
}

// slackSpec is the installed Slack webhook job. extra carries the
// user's chosen --webhook-url, --watch, --interval. KeepAlive=true so
// launchd restarts the watcher if it crashes (same as notify: it's a
// long-lived loop).
func slackSpec(extra []string) agentSpec {
	return agentSpec{Label: SlackLabel,
		Args:    append([]string{"slack"}, extra...),
		LogBase: "commandem-slack.log", KeepAlive: true, ThrottleInterval: 30}
}

// claudeCheckSpec is the periodic claude-version watcher: a one-shot
// `commandem claude-check --notify` that launchd re-runs every
// intervalSeconds (RunAtLoad fires it once at login too). KeepAlive is
// false because it exits each run; StartInterval drives the cadence.
func claudeCheckSpec(intervalSeconds int) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 3600
	}
	return agentSpec{Label: ClaudeCheckLabel,
		Args:          []string{"claude-check", "--notify"},
		LogBase:       "commandem-claude-check.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// ClaudeCheckPlistPath returns the watcher's LaunchAgent plist location.
func ClaudeCheckPlistPath() (string, error) { return plistPathFor(ClaudeCheckLabel) }

// ClaudeCheckInstall installs the periodic version watcher at the given
// interval (seconds).
func ClaudeCheckInstall(binPath string, intervalSeconds int) error {
	return installSpec(claudeCheckSpec(intervalSeconds), binPath)
}

// ClaudeCheckUninstall stops + removes the watcher.
func ClaudeCheckUninstall() error { return uninstallFor(ClaudeCheckLabel) }

// linksSpec is the periodic link-check routine: a one-shot `commandem links`
// that launchd re-runs every intervalSeconds (RunAtLoad fires it once at
// install too). One-shot (KeepAlive=false); StartInterval drives cadence.
func linksSpec(intervalSeconds int, extra []string) agentSpec {
	if intervalSeconds <= 0 {
		intervalSeconds = 86400 // daily
	}
	return agentSpec{Label: LinksLabel,
		Args:          append([]string{"links"}, extra...),
		LogBase:       "commandem-links.log",
		KeepAlive:     false,
		StartInterval: intervalSeconds}
}

// LinksPlistPath returns the link-check LaunchAgent plist location.
func LinksPlistPath() (string, error) { return plistPathFor(LinksLabel) }

// LinksInstall installs the periodic link-check routine at the given
// interval (seconds). extra carries the user's flags (e.g. a pattern).
func LinksInstall(binPath string, intervalSeconds int, extra []string) error {
	return installSpec(linksSpec(intervalSeconds, extra), binPath)
}

// LinksUninstall stops + removes the link-check routine.
func LinksUninstall() error { return uninstallFor(LinksLabel) }

// SlackPlistPath returns the Slack LaunchAgent plist location.
func SlackPlistPath() (string, error) { return plistPathFor(SlackLabel) }

// SlackInstall installs the Slack webhook agent. extraArgs carry the
// user's flags (e.g. --webhook-url, --watch, --interval).
func SlackInstall(binPath string, extraArgs []string) error {
	return installSpec(slackSpec(extraArgs), binPath)
}

// SlackUninstall stops + removes the Slack agent.
func SlackUninstall() error { return uninstallFor(SlackLabel) }

// NotifyPlistPath returns the notify LaunchAgent plist location.
func NotifyPlistPath() (string, error) { return plistPathFor(NotifyLabel) }

// NotifyInstall installs the notification watcher agent. extraArgs
// carry the user's flags (e.g. --interval 60s).
func NotifyInstall(binPath string, extraArgs []string) error {
	return installSpec(notifySpec(extraArgs), binPath)
}

// NotifyUninstall stops + removes the notify agent.
func NotifyUninstall() error { return uninstallFor(NotifyLabel) }

func plistPathFor(label string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}

func logPathFor(base string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Logs", base), nil
}

// PlistPath returns the user-scope daemon LaunchAgent plist location.
func PlistPath() (string, error) { return plistPathFor(Label) }

// RunnerPlistPath returns the runner LaunchAgent plist location.
func RunnerPlistPath() (string, error) { return plistPathFor(RunnerLabel) }

// LogPath returns where the daemon's stdout/stderr land.
func LogPath() (string, error) {
	return logPathFor("commandem-daemon.log")
}

const plistTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>{{.Label}}</string>
    <key>ProgramArguments</key>
    <array>
        <string>{{.BinPath}}</string>
{{range .Args}}        <string>{{.}}</string>
{{end}}    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    {{if .KeepAlive}}<true/>{{else}}<false/>{{end}}
{{if gt .StartInterval 0}}    <key>StartInterval</key>
    <integer>{{.StartInterval}}</integer>
{{end}}{{if gt .ThrottleInterval 0}}    <key>ThrottleInterval</key>
    <integer>{{.ThrottleInterval}}</integer>
{{end}}
    <key>StandardOutPath</key>
    <string>{{.LogPath}}</string>
    <key>StandardErrorPath</key>
    <string>{{.LogPath}}</string>
    <key>EnvironmentVariables</key>
    <dict>
        <key>PATH</key>
        <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin</string>
    </dict>
</dict>
</plist>
`

// renderPlistAgent materializes the plist XML for one agent spec.
func renderPlistAgent(spec agentSpec, binPath, logPath string) ([]byte, error) {
	tmpl, err := template.New("plist").Parse(plistTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, struct {
		Label, BinPath, LogPath string
		Args                    []string
		KeepAlive               bool
		StartInterval           int
		ThrottleInterval        int
	}{
		Label:            spec.Label,
		BinPath:          binPath,
		LogPath:          logPath,
		Args:             spec.Args,
		KeepAlive:        spec.KeepAlive,
		StartInterval:    spec.StartInterval,
		ThrottleInterval: spec.ThrottleInterval,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderPlist is the daemon wrapper, signature preserved so the
// existing daemon test exercises the daemon plist exactly.
func renderPlist(binPath, logPath string) ([]byte, error) {
	return renderPlistAgent(daemonSpec(), binPath, logPath)
}

// installSpec writes a spec's plist to ~/Library/LaunchAgents and
// (re)loads it. binPath must be absolute (os.Executable). Idempotent:
// an already-loaded job is unloaded first.
func installSpec(spec agentSpec, binPath string) error {
	if !filepath.IsAbs(binPath) {
		return errors.New("binPath must be absolute (use os.Executable)")
	}
	migrateLegacyLabel(spec.Label) // Polaris->Commandem: retire the old-prefix job first
	plistPath, err := plistPathFor(spec.Label)
	if err != nil {
		return err
	}
	logPath, err := logPathFor(spec.LogBase)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return fmt.Errorf("create log dir: %w", err)
	}
	plist, err := renderPlistAgent(spec, binPath, logPath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(plistPath, plist, 0o644); err != nil {
		return fmt.Errorf("write plist: %w", err)
	}
	// Idempotent reload: unload first (suppress error if not loaded),
	// then load. Using the legacy load/unload form for broad macOS
	// compatibility; bootstrap/bootout works on newer launchd too but
	// requires uid-based domain notation.
	_ = exec.Command("launchctl", "unload", plistPath).Run() // idempotent unload; may not be loaded yet
	out, err := exec.Command("launchctl", "load", plistPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl load: %w (%s)",
			err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Install installs the daemon agent (public API unchanged).
func Install(binPath string) error { return installSpec(daemonSpec(), binPath) }

// RunnerInstall installs the phase-15b runner agent. extraArgs are
// the user's runner flags (e.g. --interval, --budget-runs,
// --auto-execute); the installed job always runs with --from-launchd
// so it honors the stop sentinel rather than clearing it.
func RunnerInstall(binPath string, extraArgs []string) error {
	return installSpec(runnerSpec(extraArgs), binPath)
}

// uninstallFor unloads + removes a label's plist. Safe when nothing
// is installed (no-op unload, ignored ENOENT on remove).
func uninstallFor(label string) error {
	plistPath, err := plistPathFor(label)
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", plistPath).Run() // idempotent; may not be loaded
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove plist: %w", err)
	}
	return nil
}

// migrateLegacyLabel unloads + removes the pre-rename (com.scarcrux.polaris.*)
// plist for the SAME job id before its commandem-prefixed replacement is
// installed, so the Polaris->Commandem rename never leaves a duplicate agent
// running under the old brand. No-op under a custom COMMANDEM_LABEL_PREFIX (the
// new label won't carry the default prefix) or when no legacy plist exists.
func migrateLegacyLabel(newLabel string) {
	if !strings.HasPrefix(newLabel, defaultLabelPrefix) {
		return
	}
	legacy := legacyLabelPrefix + strings.TrimPrefix(newLabel, defaultLabelPrefix)
	if legacy != newLabel {
		_ = uninstallFor(legacy) // idempotent: unload + rm the old plist
	}
}

// Uninstall stops the daemon and removes its plist (public API
// unchanged).
func Uninstall() error { return uninstallFor(Label) }

// RunnerUninstall stops + removes the runner agent.
func RunnerUninstall() error { return uninstallFor(RunnerLabel) }

// Status reports whether the daemon job is loaded and (if so) its PID.
func Status() (loaded bool, pid int, err error) { return statusForLabel(Label) }

// RunnerStatus reports whether the runner agent is loaded and its PID.
func RunnerStatus() (loaded bool, pid int, err error) {
	return statusForLabel(RunnerLabel)
}

// statusForLabel reports whether a launchd job is loaded and (if so)
// its PID. PID is 0 when loaded but not currently running.
func statusForLabel(label string) (loaded bool, pid int, err error) {
	out, err := exec.Command("launchctl", "list", label).Output()
	if err != nil {
		// launchctl list <label> returns non-zero when the job isn't
		// loaded; that's "not loaded," not an error.
		return false, 0, nil
	}
	// Output is a plist-like blob with "PID" = <n> on its own line when
	// the job has an active process. We parse leniently.
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, `"PID" =`) {
			continue
		}
		// Format: `"PID" = 12345;`
		rest := strings.TrimPrefix(line, `"PID" =`)
		rest = strings.TrimSpace(rest)
		rest = strings.TrimSuffix(rest, ";")
		if n, perr := parsePositiveInt(rest); perr == nil {
			pid = n
		}
		break
	}
	return true, pid, nil
}

func parsePositiveInt(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("non-digit")
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
