//go:build windows

package approvals

import "context"

func psStartDefault(_ context.Context, pid int) (string, error) { return procStarted(pid), nil }
