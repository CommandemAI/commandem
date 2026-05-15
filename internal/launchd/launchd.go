// Package launchd manages the user-scope LaunchAgent plist that keeps
// `polaris daemon` running across logout. Replaces the manual steps in
// the v0.4.0 release notes (write plist + launchctl load) with a
// single `polaris launchd install`.
//
// Scope: user-only (~/Library/LaunchAgents); polaris is a personal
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

// Label is the launchd job identifier. Matches the Bundle ID convention
// even though polaris isn't a bundled app; launchctl doesn't care.
const Label = "<old-bundle-prefix>.polaris.daemon"

// PlistPath returns the user-scope LaunchAgent plist location.
func PlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist"), nil
}

// LogPath returns where the daemon's stdout/stderr land.
func LogPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Logs", "polaris-daemon.log"), nil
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
        <string>daemon</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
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

// renderPlist materializes the plist XML for the given polaris binary path.
func renderPlist(binPath, logPath string) ([]byte, error) {
	tmpl, err := template.New("plist").Parse(plistTemplate)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, struct{ Label, BinPath, LogPath string }{
		Label:   Label,
		BinPath: binPath,
		LogPath: logPath,
	})
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Install writes the plist to ~/Library/LaunchAgents and bootstraps it
// via `launchctl bootstrap`. binPath should be the absolute path to
// the polaris binary (from os.Executable). Idempotent: if a plist is
// already loaded, it's unloaded first.
func Install(binPath string) error {
	if !filepath.IsAbs(binPath) {
		return errors.New("binPath must be absolute (use os.Executable)")
	}
	plistPath, err := PlistPath()
	if err != nil {
		return err
	}
	logPath, err := LogPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return fmt.Errorf("create log dir: %w", err)
	}
	plist, err := renderPlist(binPath, logPath)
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
	_ = exec.Command("launchctl", "unload", plistPath).Run()
	out, err := exec.Command("launchctl", "load", plistPath).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl load: %w (%s)",
			err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Uninstall stops the daemon and removes the plist. Safe to call when
// nothing is installed (no-op for the unload, ignored ENOENT on remove).
func Uninstall() error {
	plistPath, err := PlistPath()
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "unload", plistPath).Run()
	if err := os.Remove(plistPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove plist: %w", err)
	}
	return nil
}

// Status reports whether the launchd job is loaded and (if so) its PID.
// PID is 0 when the job is loaded but not currently running (KeepAlive
// will respawn it shortly).
func Status() (loaded bool, pid int, err error) {
	out, err := exec.Command("launchctl", "list", Label).Output()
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
