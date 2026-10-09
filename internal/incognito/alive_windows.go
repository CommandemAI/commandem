//go:build windows

package incognito

import "github.com/Scarcrux/commandem/internal/process"

func processAlive(pid int) bool { return process.Alive(pid) }
