package runcapture

import (
	"errors"
	"fmt"
	"regexp"
)

// ErrCaptureResourceDenied distinguishes a denied file resource from a child
// process request. Such refusals also wrap ErrInvalidCapture.
var ErrCaptureResourceDenied = errors.New("capture could not read a required file resource")

// Git's warn_on_fopen_errors emits this C-locale diagnostic for inaccessible
// optional attributes/excludes, then its caller may continue successfully.
// Git preserves newlines in filenames; allow them inside the quoted path.
// Keep the exact warning prefix and errno suffix, not an isolated phrase.
var captureReadResourceDeniedRE = regexp.MustCompile(`(?ms)^warning: unable to access '.+?': (?:Operation not permitted|Permission denied)\r?$`)

// captureReadResourceRefusal is invoked for successful and failed confined Git
// commands, before callers can accept a silently omitted optional resource.
func captureReadResourceRefusal(phase, stderr string) error {
	if !captureReadResourceDeniedRE.MatchString(stderr) {
		return nil
	}
	// Do not echo the path or configuration content: either can contain private
	// values. A denied file read is distinct from an attempted child process.
	return fmt.Errorf("%w: %w: git %s could not read a file resource under confinement; capture will not continue with that resource omitted or retry unconfined. Capture refused and worktree kept. Inspect or commit the worktree changes with your own Git, or bring reviewed changes in by hand", ErrInvalidCapture, ErrCaptureResourceDenied, phase)
}
