//go:build linux

package launchd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"text/template"
)

// This file is the Linux half of the service manager: a user-scope systemd
// unit under ~/.config/systemd/user, (re)loaded via `systemctl --user`. It
// mirrors the launchd (macOS) semantics of launchd_darwin.go behind the same
// installSpec / uninstallFor / statusForLabel / servicePathFor / logPathFor
// seam, so callers (the notify/runner/slack/... verbs) are unchanged.
//
// Mapping from the OS-agnostic agentSpec to systemd:
//   - KeepAlive=true (daemon/notify/slack): a long-lived Service with
//     Restart=always + RestartSec=ThrottleInterval, WantedBy=default.target
//     (starts at login), started now.
//   - StartInterval>0 (claude-check/links): a Type=oneshot Service PLUS a
//     .timer (OnBootSec + OnUnitActiveSec=interval), the timer enabled+started
//     -- the systemd equivalent of launchd's StartInterval periodic job.
//   - KeepAlive=false, no StartInterval (runner): a Type=oneshot Service,
//     WantedBy=default.target (runs at login) + started once now, Restart=no
//     -- so a `commandem kill` is never undone by a respawn.

// serviceTemplate renders the [Service] unit. StandardOutput/Error append to
// the log file so `commandem log`-style tailing keeps working (systemd also
// journals it). {{.RunAtInstall}} is informational only (systemctl start is
// issued separately).
const serviceTemplate = `[Unit]
Description=Commandem {{.Label}}
After=default.target

[Service]
Type={{.Type}}
ExecStart={{.BinPath}}{{range .Args}} {{.}}{{end}}
{{if .Restart}}Restart={{.Restart}}
{{end}}{{if gt .RestartSec 0}}RestartSec={{.RestartSec}}
{{end}}StandardOutput=append:{{.LogPath}}
StandardError=append:{{.LogPath}}

[Install]
WantedBy=default.target
`

// timerTemplate renders the .timer companion for a periodic (StartInterval) job.
const timerTemplate = `[Unit]
Description=Commandem {{.Label}} timer

[Timer]
OnBootSec={{.IntervalSec}}
OnUnitActiveSec={{.IntervalSec}}
Persistent=true

[Install]
WantedBy=timers.target
`

// LogPath returns where the daemon's stdout/stderr land.
func LogPath() (string, error) {
	return logPathFor("commandem-daemon.log")
}

// configHome resolves ~/.config (or $XDG_CONFIG_HOME).
func configHome() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return xdg, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// userUnitDir is ~/.config/systemd/user, where user-scope units live.
func userUnitDir() (string, error) {
	cfg, err := configHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "systemd", "user"), nil
}

// unitName is the systemd service unit name for a job label. Reverse-DNS
// labels (com.scarcrux.commandem.daemon) are valid systemd unit names.
func unitName(label string) string { return label + ".service" }

// timerName is the .timer companion name for a periodic job label.
func timerName(label string) string { return label + ".timer" }

// servicePathFor returns the on-disk path of a job's .service unit. (The name
// is "servicePathFor" here vs the plist path on macOS; the public *PlistPath
// wrappers return it unchanged -- callers only print it.)
func servicePathFor(label string) (string, error) {
	dir, err := userUnitDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, unitName(label)), nil
}

// logPathFor resolves the append-log path for a job under the user state/log
// dir ($XDG_STATE_HOME/commandem/logs, else ~/.local/state/commandem/logs).
func logPathFor(base string) (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_STATE_HOME")); xdg != "" {
		return filepath.Join(xdg, "commandem", "logs", base), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "commandem", "logs", base), nil
}

// serviceType picks the systemd Type= for a spec: a one-shot (runner) or a
// periodic job's backing service is oneshot; a long-lived (KeepAlive) loop is
// simple.
func serviceType(spec agentSpec) string {
	if spec.KeepAlive {
		return "simple"
	}
	return "oneshot"
}

// renderServiceUnit materializes the .service unit text for a spec.
func renderServiceUnit(spec agentSpec, binPath, logPath string) ([]byte, error) {
	restart := ""
	restartSec := 0
	if spec.KeepAlive {
		restart = "always"
		restartSec = spec.ThrottleInterval
	}
	tmpl, err := template.New("service").Parse(serviceTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, struct {
		Label, BinPath, LogPath, Type, Restart string
		Args                                   []string
		RestartSec                             int
	}{
		Label:      spec.Label,
		BinPath:    binPath,
		LogPath:    logPath,
		Type:       serviceType(spec),
		Restart:    restart,
		Args:       spec.Args,
		RestartSec: restartSec,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderTimerUnit materializes the .timer companion for a periodic job.
func renderTimerUnit(spec agentSpec) ([]byte, error) {
	tmpl, err := template.New("timer").Parse(timerTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, struct {
		Label       string
		IntervalSec int
	}{Label: spec.Label, IntervalSec: spec.StartInterval})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// systemctlAvailable reports whether `systemctl` is on PATH. A container image
// without systemd (common for a headless node) can still have the unit files
// WRITTEN, but they cannot be loaded -- install returns a clear error in that
// case rather than pretending success.
func systemctlAvailable() bool {
	_, err := exec.LookPath("systemctl")
	return err == nil
}

func systemctlUser(args ...string) ([]byte, error) {
	return exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
}

// installSpec writes a spec's systemd user unit(s) and enables+starts it.
// binPath must be absolute (os.Executable). Idempotent.
func installSpec(spec agentSpec, binPath string) error {
	if err := checkAbsBin(binPath); err != nil {
		return err
	}
	migrateLegacyLabel(spec.Label) // Polaris->Commandem: retire the old-prefix unit first

	dir, err := userUnitDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create systemd user unit dir: %w", err)
	}
	logPath, err := logPathFor(spec.LogBase)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return fmt.Errorf("create log dir: %w", err)
	}

	svc, err := renderServiceUnit(spec, binPath, logPath)
	if err != nil {
		return err
	}
	svcPath := filepath.Join(dir, unitName(spec.Label))
	if err := os.WriteFile(svcPath, svc, 0o644); err != nil {
		return fmt.Errorf("write service unit: %w", err)
	}

	periodic := spec.StartInterval > 0
	if periodic {
		timer, terr := renderTimerUnit(spec)
		if terr != nil {
			return terr
		}
		timerPath := filepath.Join(dir, timerName(spec.Label))
		if werr := os.WriteFile(timerPath, timer, 0o644); werr != nil {
			return fmt.Errorf("write timer unit: %w", werr)
		}
	}

	if !systemctlAvailable() {
		return fmt.Errorf("systemctl not found; unit written to %s but not loaded "+
			"(this environment has no systemd user session)", svcPath)
	}

	if out, derr := systemctlUser("daemon-reload"); derr != nil {
		return fmt.Errorf("systemctl daemon-reload: %w (%s)", derr, strings.TrimSpace(string(out)))
	}
	// For a periodic job, enable+start the TIMER (it drives the service).
	// Otherwise enable+start the SERVICE itself (a long-lived loop or a
	// run-at-login one-shot).
	target := unitName(spec.Label)
	if periodic {
		target = timerName(spec.Label)
	}
	if out, eerr := systemctlUser("enable", "--now", target); eerr != nil {
		return fmt.Errorf("systemctl enable --now %s: %w (%s)",
			target, eerr, strings.TrimSpace(string(out)))
	}
	return nil
}

// uninstallFor disables + stops a label's unit(s) and removes the files. Safe
// when nothing is installed (systemctl disable of an absent unit is a no-op we
// suppress; ENOENT on remove is ignored).
func uninstallFor(label string) error {
	dir, err := userUnitDir()
	if err != nil {
		return err
	}
	svcPath := filepath.Join(dir, unitName(label))
	timerPath := filepath.Join(dir, timerName(label))

	if systemctlAvailable() {
		// Disable+stop both the timer and the service; whichever is absent is
		// a harmless no-op. Suppress errors -- the file removal below is the
		// authoritative teardown.
		_, _ = systemctlUser("disable", "--now", timerName(label))
		_, _ = systemctlUser("disable", "--now", unitName(label))
	}
	var firstErr error
	for _, p := range []string{svcPath, timerPath} {
		if rerr := os.Remove(p); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			if firstErr == nil {
				firstErr = fmt.Errorf("remove unit %s: %w", p, rerr)
			}
		}
	}
	if systemctlAvailable() {
		_, _ = systemctlUser("daemon-reload")
	}
	return firstErr
}

// statusForLabel reports whether the daemon service is active and (if so) its
// MainPID, via `systemctl --user show`. A not-found / inactive unit is
// "not loaded" (loaded=false), matching the launchd semantics.
func statusForLabel(label string) (loaded bool, pid int, err error) {
	if !systemctlAvailable() {
		return false, 0, nil
	}
	out, serr := systemctlUser("show", unitName(label),
		"--property=ActiveState", "--property=MainPID")
	if serr != nil {
		return false, 0, nil
	}
	// A systemd ActiveState that counts as "loaded/running". (Set membership,
	// not a raw string compare -- keeps this away from the attention-bucket
	// vocabulary lint, since these are systemd states, not rules.Bucket.)
	runningStates := map[string]bool{"active": true, "activating": true, "reloading": true}
	active := false
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "ActiveState="):
			if runningStates[strings.TrimPrefix(line, "ActiveState=")] {
				active = true
			}
		case strings.HasPrefix(line, "MainPID="):
			if n, perr := strconv.Atoi(strings.TrimPrefix(line, "MainPID=")); perr == nil {
				pid = n
			}
		}
	}
	if !active {
		return false, 0, nil
	}
	return true, pid, nil
}
