//go:build windows

package main

import "os/exec"

func slotDetachAttrs(c *exec.Cmd) {}
