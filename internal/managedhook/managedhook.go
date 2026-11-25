// Package managedhook is the one whole-file managed git hook mechanism:
// Commandem owns a hook file only when the file carries Commandem's marker.
// A file without the marker is foreign and is never overwritten or removed.
// A marked file that differs from the current script is outdated and is
// updated in place, so a fleet sweep rolls out hook changes.
//
// internal/health distributes the roadmap-binding pre-push hook and the
// ticket-stamp prepare-commit-msg hook through it; internal/commitidentity
// distributes the commit-identity pre-commit hook. The package holds no
// policy and prints nothing: callers decide what to say.
package managedhook

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// State is what a hooks directory holds for one hook file.
type State string

const (
	Missing  State = "missing"  // no file
	Current  State = "current"  // ours, byte-identical to the script
	Outdated State = "outdated" // ours (marker), but not the current script
	Foreign  State = "foreign"  // a file without our marker
)

// ErrForeign is returned when a marker-less hook file is in the way.
var ErrForeign = errors.New("foreign hook present")

// Inspect reports the state of hookFile in hooksDir.
func Inspect(hooksDir, hookFile, marker, script string) State {
	data, err := os.ReadFile(filepath.Join(hooksDir, hookFile))
	switch {
	case err != nil:
		return Missing
	case string(data) == script:
		return Current
	case strings.Contains(string(data), marker):
		return Outdated
	default:
		return Foreign
	}
}

// Install writes script to hooksDir/hookFile (0755), creating the directory.
// Never-clobber is checked at write time: a marker-less file yields ErrForeign
// and is left byte-identical.
func Install(hooksDir, hookFile, marker, script string) error {
	hookPath := filepath.Join(hooksDir, hookFile)
	if data, err := os.ReadFile(hookPath); err == nil && !strings.Contains(string(data), marker) {
		return ErrForeign
	}
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(hookPath, []byte(script), 0o755)
}

// Remove deletes OUR copy of hookFile. It reports false with a nil error when
// nothing is installed, and ErrForeign when the file is not ours.
func Remove(hooksDir, hookFile, marker string) (bool, error) {
	hookPath := filepath.Join(hooksDir, hookFile)
	data, err := os.ReadFile(hookPath)
	if err != nil {
		return false, nil
	}
	if !strings.Contains(string(data), marker) {
		return false, ErrForeign
	}
	if err := os.Remove(hookPath); err != nil {
		return false, err
	}
	return true, nil
}
