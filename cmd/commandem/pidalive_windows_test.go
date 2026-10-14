//go:build windows

package main

import "github.com/CommandemAI/commandem/internal/process"

// pidGone is the Windows counterpart to pidalive_unix_test.go's pidGone,
// built on internal/process.Alive (OpenProcess + WaitForSingleObject) instead
// of a POSIX signal-0 probe.
func pidGone(pid int) bool { return !process.Alive(pid) }
