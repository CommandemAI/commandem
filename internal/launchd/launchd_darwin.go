//go:build darwin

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

// This file is the macOS half of the service manager: a user-scope launchd
// LaunchAgent plist under ~/Library/LaunchAgents, (re)loaded via launchctl.
// The OS-agnostic labels/specs/public wrappers live in launchd.go.

// LogPath returns where the daemon's stdout/stderr land.
func LogPath() (string, error) {
	return logPathFor("commandem-daemon.log")
}

func servicePathFor(label string) (string, error) {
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
	if err := checkAbsBin(binPath); err != nil {
		return err
	}
	migrateLegacyLabel(spec.Label) // Polaris->Commandem: retire the old-prefix job first
	plistPath, err := servicePathFor(spec.Label)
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

// uninstallFor unloads + removes a label's plist. Safe when nothing
// is installed (no-op unload, ignored ENOENT on remove).
func uninstallFor(label string) error {
	plistPath, err := servicePathFor(label)
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", plistPath).Run() // idempotent; may not be loaded
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove plist: %w", err)
	}
	return nil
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
