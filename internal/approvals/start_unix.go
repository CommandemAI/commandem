//go:build !windows

package approvals

import (
	"os/exec"
	"strconv"
	"strings"
)

// procStarted returns `ps -p PID -o lstart=` (trimmed) or "" on failure.
// Opaque equality compare only (a pid-reuse guard), never parsed. A
// local copy so this package does not import internal/agents (which
// imports this package).
func procStarted(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
