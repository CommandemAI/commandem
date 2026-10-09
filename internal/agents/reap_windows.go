//go:build windows

package agents

import (
	"fmt"
	"os/exec"
)

func reapProcessGroup(cmd *exec.Cmd) {
	// Start checks Err before creating the child. Do not launch an agent whose
	// descendants cannot be confined and reaped when the owner cancels it.
	if cmd.Err == nil {
		cmd.Err = fmt.Errorf("agent process session and process-group cancellation: not supported on Windows yet")
	}
	cmd.Cancel = func() error { return fmt.Errorf("agent process-group kill: not supported on Windows yet") }
}
