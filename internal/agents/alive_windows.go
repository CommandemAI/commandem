//go:build windows

package agents

import "github.com/CommandemAI/commandem/internal/process"

func pidAlive(pid int) bool { return process.Alive(pid) }
