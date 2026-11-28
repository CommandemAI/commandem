//go:build windows

package main

// matrixSpawnRefresh is a no-op on Windows (no detached-session support here).
var matrixSpawnRefresh = func(origin string) bool { return false }
