//go:build windows

package agents

import "github.com/Scarcrux/commandem/internal/process"

func pidAlive(pid int) bool { return process.Alive(pid) }
