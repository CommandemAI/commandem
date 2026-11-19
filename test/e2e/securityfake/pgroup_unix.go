//go:build darwin || linux

package main

import "syscall"

// processGroup returns this process's group id for the suite's cleanup ledger.
func processGroup() (int, error) { return syscall.Getpgrp(), nil }
