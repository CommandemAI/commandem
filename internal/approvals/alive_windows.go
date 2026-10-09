//go:build windows

package approvals

import "github.com/Scarcrux/commandem/internal/process"

func pidAlive(pid int) bool { return process.Alive(pid) }
