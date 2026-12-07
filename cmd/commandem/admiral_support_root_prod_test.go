//go:build !commandem_testsupport

package main

import "testing"

// Guard: a production build ignores every support-root variable on the
// lane-control authority path.
func TestProductionLaneControlRootIgnoresEnvironment(t *testing.T) {
	for _, k := range []string{"COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME", "HOME"} {
		t.Setenv(k, t.TempDir())
	}
	if dir, ok := admiralLaneControlRootOverride(); ok || dir != "" {
		t.Fatalf("production override = %q, %v; want none", dir, ok)
	}
}
