//go:build windows

package main

import "errors"

// spawnUsageRefresh is unavailable on Windows; the gate then simply waits.
func spawnUsageRefresh(string) error { return errors.New("usage refresh spawn unsupported on windows") }
