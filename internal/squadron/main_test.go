package squadron

import (
	"os"
	"testing"
)

// TestMain pins a private support dir and home so no test resolves the real
// one. Without it, tests that reach support state passed only under
// `make test` (which exports a private HOME) and tripped
// TEST_SUPPORT_RESOLUTION_REFUSED under a bare `go test`, the same pattern
// internal/playstore/main_test.go already uses.
func TestMain(m *testing.M) {
	d, err := os.MkdirTemp("", "squadron-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("COMMANDEM_SUPPORT_DIR", d)
	os.Setenv("COMMANDEM_HOME", d)
	code := m.Run()
	os.RemoveAll(d)
	os.Exit(code)
}
