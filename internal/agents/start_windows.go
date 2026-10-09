//go:build windows

package agents

import "github.com/Scarcrux/commandem/internal/process"

func ProcLstart(pid int) string { return process.StartTime(pid) }
