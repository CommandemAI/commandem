package agents

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
)

// Claude 2.1.341 requires explicit account-switch consent for -p resumes.
// Probe the resolved executable so private installs and test binaries receive
// the same version gate. Unknown versions retain the older argv contract.
func claudeAccountSwitchArgs(bin string) []string {
	if bin == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) == 0 {
		return nil
	}
	order, err := clitracking.CompareVersions(fields[0], "2.1.341")
	if err != nil || order < 0 {
		return nil
	}
	return []string{"--allow-account-switch"}
}
