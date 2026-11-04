//go:build windows

package main

// weekSpawnRefresh is a no-op on Windows (no detached-session support here);
// the PR cache simply stays as last written.
var weekSpawnRefresh = func() {}
