//go:build !windows

package approvals

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
)

func psStartDefault(ctx context.Context, pid int) (string, error) {
	out, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
