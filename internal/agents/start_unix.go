//go:build !windows

package agents

import (
	"os/exec"
	"strconv"
	"strings"
)

// ProcLstart returns `ps -p PID -o lstart=` (trimmed) for pid, or ""
// on any failure. The opaque string is BSD ps's fixed-format start
// time ("Mon May 19 15:32:25 2026") - locale-stable on the same
// machine, sufficient for opaque equality compare. We don't parse it.
// Exported so cmd/commandem can populate AgentRun.ProcStarted at the
// sites that set PID (runner.go, agentq.go).
func ProcLstart(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
