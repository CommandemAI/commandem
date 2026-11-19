//go:build windows

package approvals

import "github.com/CommandemAI/commandem/internal/process"

func procStarted(pid int) string { return process.StartTime(pid) }
