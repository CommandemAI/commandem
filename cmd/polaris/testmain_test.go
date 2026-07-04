package main

import (
	"os"
	"strings"
	"testing"
)

// TestMain scrubs every GIT_* variable from the test process env before any
// test runs. The pre-commit framework exports GIT_INDEX_FILE
// (`.git/next-index-N.lock`) while hooks run, and tests here both build git
// fixture repos AND call production code that shells `git` in-process -- an
// inherited GIT_INDEX_FILE makes all of it operate against the REAL repo's
// staging index: empty fixture trees, phantom deletions, "invalid object"
// commits, and lock collisions inside the real .git. That was the entire
// class of "fails only under pre-commit" flakes. Scrubbing once here keeps
// every fixture and every in-process git child hermetic.
func TestMain(m *testing.M) {
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if i := strings.IndexByte(kv, '='); i > 0 {
				os.Unsetenv(kv[:i])
			}
		}
	}
	os.Exit(m.Run())
}
